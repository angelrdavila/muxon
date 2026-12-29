package provider

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// maxRetryAfter bounds the wait that a provider can ask for.
const maxRetryAfter = time.Minute

// RetryableStatus reports whether the same request may succeed later. Other
// errors, such as a wrong key or an unknown model, stay the same.
func RetryableStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooEarly, http.StatusTooManyRequests:
		return true
	}
	return code >= http.StatusInternalServerError
}

// RetryAfter reads the Retry-After header, in seconds or as a date. It returns at
// most a minute, and zero when the header is missing or in the past.
func RetryAfter(header http.Header, now time.Time) time.Duration {
	value := strings.TrimSpace(header.Get("Retry-After"))
	var wait time.Duration
	if seconds, err := strconv.ParseFloat(value, 64); err == nil {
		wait = time.Duration(min(seconds, maxRetryAfter.Seconds()) * float64(time.Second))
	} else if at, err := http.ParseTime(value); err == nil {
		wait = at.Sub(now)
	}
	return max(0, min(wait, maxRetryAfter))
}

// Providers word this error differently and few give it a code, so the patterns
// look for an input that is over a size, in either order.
const (
	inputWords = `(context[ _-]?(length|window|size)|prompt|input[ _-]?(tokens?|length)|(number of|total|many) tokens)`
	overWords  = `(exceed|too (long|large|many|big)|maximum|longer than)`
)

var (
	inputTooLong = regexp.MustCompile(`(?is)` + inputWords + `.{0,80}` + overWords)
	tooLongInput = regexp.MustCompile(`(?is)` + overWords + `.{0,80}` + inputWords)
)

// IsContextLength reports whether an error reply says that the request is too
// long for the model.
func IsContextLength(code int, body string) bool {
	switch code {
	case http.StatusRequestEntityTooLarge:
		return true
	case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusInternalServerError:
		return inputTooLong.MatchString(body) || tooLongInput.MatchString(body)
	}
	return false
}
