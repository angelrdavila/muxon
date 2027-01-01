package director

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/contextengine"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

const (
	// MaxGoalPictures is how many pictures of the user go to the model. Those of earlier
	// goals make room for new ones.
	MaxGoalPictures = 8

	// maxPictures is how many pictures that tools took go to the model. When there are
	// more, only the latest keptPictures stay, so that the start of the conversation does
	// not change with every new one and the provider can keep it in its cache.
	maxPictures  = 4
	keptPictures = 2

	// maxPictureFailures is how many requests in a row may fail on the server and then work
	// without their pictures, before a server that took pictures earlier counts as one
	// that takes none.
	maxPictureFailures = 2

	visionLimit = 10 * time.Second
)

// Why a model gets no picture.
const (
	blindModel   = "you can't see pictures"
	goneForever  = "its file was removed or changed"
	refusedReply = "the server takes no pictures, so you can't see them"
	failedReply  = "the server failed to answer with it, so you can't see it right now"
)

// Vision remembers which models see pictures. It is safe for concurrent use.
type Vision struct {
	mu sync.Mutex
	// sees has what the providers said, and that a server refused a picture.
	sees map[string]bool
	// took has the models that answered a request with pictures, and failures how many
	// requests in a row failed since then and worked without.
	took     map[string]bool
	failures map[string]int
}

// NewVision returns a Vision that knows nothing yet.
func NewVision() *Vision {
	return &Vision{sees: map[string]bool{}, took: map[string]bool{}, failures: map[string]int{}}
}

func visionKey(model *config.ModelDef) string { return model.Provider + "\n" + model.Model }

// refuse records that the server of a model takes no pictures.
func (v *Vision) refuse(model *config.ModelDef) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.sees[visionKey(model)] = false
}

// accepted records that the server of a model answered a request with pictures.
func (v *Vision) accepted(model *config.ModelDef) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.took[visionKey(model)] = true
	v.failures[visionKey(model)] = 0
}

// worked reports whether the server of a model ever answered a request with pictures.
func (v *Vision) worked(model *config.ModelDef) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.took[visionKey(model)]
}

// refuses reports whether err, after which the same request worked without its pictures,
// shows that the server takes none. A server that took some before can also have failed for
// another reason, so it takes more than one failure unless the server turned the request
// down.
func (v *Vision) refuses(model *config.ModelDef, err error) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	key := visionKey(model)
	v.failures[key]++
	return !v.took[key] || turnedDown(err) || v.failures[key] >= maxPictureFailures
}

func turnedDown(err error) bool {
	var failed *provider.APIError
	return errors.As(err, &failed) && failed.StatusCode >= http.StatusBadRequest && failed.StatusCode < http.StatusInternalServerError
}

// of reports whether a model sees pictures: what the server showed comes before the
// profile, and the profile before what the provider says. A model that nobody knows
// sees none.
func (v *Vision) of(ctx context.Context, model *config.ModelDef, p provider.Provider) bool {
	v.mu.Lock()
	sees, known := v.sees[visionKey(model)]
	v.mu.Unlock()
	if known {
		return sees
	}
	if said := model.Capabilities.Vision; said != nil {
		return *said
	}
	reporter, ok := p.(provider.VisionReporter)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, visionLimit)
	defer cancel()
	sees, err := reporter.SeesPictures(ctx, model.Model)
	if err != nil {
		slog.Warn("the provider did not say whether the model sees pictures", "model", model.Model, "err", err)
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.sees[visionKey(model)] = sees
	return sees
}

func hasPictures(msgs []provider.Message) bool {
	return slices.ContainsFunc(msgs, func(m provider.Message) bool { return len(m.Images) > 0 })
}

// currentPictures returns msgs with only the pictures that the model gets now. The
// others leave a note. Pictures of the user and of tools are counted apart, so that what
// the user wants a page to look like is not lost when the model looks at the page. sees is
// asked only when there is a picture.
func currentPictures(msgs []provider.Message, workspace string, sees func() bool) []provider.Message {
	if !hasPictures(msgs) {
		return msgs
	}
	out := slices.Clone(msgs)
	if !sees() {
		return withoutPictures(out, blindModel)
	}
	fromUser, fromTools := 0, 0
	for i := range out {
		if slices.ContainsFunc(out[i].Images, func(image provider.Image) bool { return pictureData(workspace, image) == nil }) {
			out[i] = contextengine.WithoutPictures(out[i], goneForever)
		}
		if out[i].Role == "user" {
			fromUser += len(out[i].Images)
		} else {
			fromTools += len(out[i].Images)
		}
	}
	dropOldest(out, true, fromUser, MaxGoalPictures)
	if fromTools > maxPictures {
		dropOldest(out, false, fromTools, keptPictures)
	}
	return out
}

// dropOldest takes the oldest pictures of the user, or those of tools, out of msgs until
// at most keep of count are left.
func dropOldest(msgs []provider.Message, ofUser bool, count, keep int) {
	for i := range msgs {
		if count <= keep {
			return
		}
		if (msgs[i].Role == "user") == ofUser {
			count -= len(msgs[i].Images)
			msgs[i] = contextengine.WithoutPictures(msgs[i], contextengine.OldPicture)
		}
	}
}

func withoutPictures(msgs []provider.Message, why string) []provider.Message {
	out := slices.Clone(msgs)
	for i := range out {
		out[i] = contextengine.WithoutPictures(out[i], why)
	}
	return out
}

// pictureData returns the content of a picture, or nil when its file has something else
// now or is gone.
func pictureData(workspace string, image provider.Image) []byte {
	data, err := session.ReadPicture(workspace, image.Path)
	if err != nil {
		return nil
	}
	size, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width != image.Width || size.Height != image.Height {
		return nil
	}
	return data
}

// pictureProvider adds the content of the pictures to a request, which nothing before it
// holds. When the server refuses them, it sends the request again without.
type pictureProvider struct {
	base      provider.Provider
	workspace string
	vision    *Vision
	model     *config.ModelDef
	// failed is called when a request only worked without its pictures. If refused is true,
	// the server takes none. From then on, blind is set and no request has any.
	failed func(err error, refused bool)
	blind  bool
}

func (p *pictureProvider) load(req provider.Request) provider.Request {
	req.Messages = slices.Clone(req.Messages)
	for i, msg := range req.Messages {
		images := slices.Clone(msg.Images)
		for j := range images {
			images[j].Data = pictureData(p.workspace, images[j])
		}
		req.Messages[i].Images = images
		req.Messages[i].Content += pictureNames(images)
	}
	return req
}

// pictureNames tells the model how the user calls the pictures of a message.
func pictureNames(images []provider.Image) string {
	var names []string
	for _, image := range images {
		if image.Name != "" {
			names = append(names, strconv.Quote(image.Name))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "\n[Pictures from the user, in this order: " + strings.Join(names, ", ") + "]"
}

func (p *pictureProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	if !hasPictures(req.Messages) {
		return p.base.Complete(ctx, req)
	}
	if p.blind {
		req.Messages = withoutPictures(req.Messages, refusedReply)
		return p.base.Complete(ctx, req)
	}
	resp, err := p.base.Complete(ctx, p.load(req))
	if err == nil {
		p.vision.accepted(p.model)
	}
	if ctx.Err() != nil || !mayRefusePictures(err) {
		return resp, err
	}
	if req.OnDelta != nil {
		req.OnDelta(provider.Delta{Reset: true})
	}
	why := refusedReply
	if p.vision.worked(p.model) && !turnedDown(err) {
		why = failedReply
	}
	req.Messages = withoutPictures(req.Messages, why)
	resp, again := p.base.Complete(ctx, req)
	if again == nil {
		p.blind = p.vision.refuses(p.model, err)
		p.failed(err, p.blind)
	}
	return resp, again
}

func (p *pictureProvider) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	if !hasPictures(req.Messages) {
		return p.base.Stream(ctx, req)
	}
	return p.base.Stream(ctx, p.load(req))
}

// mayRefusePictures reports whether a request can have failed because of its pictures.
// Servers have no common way to say so, so it is every failure that has no other known
// reason. A request that is too long is shortened instead, unless its size in bytes was
// the problem.
func mayRefusePictures(err error) bool {
	var network net.Error
	if err == nil || errors.As(err, &network) {
		return false
	}
	var failed *provider.APIError
	if !errors.As(err, &failed) {
		return true
	}
	switch failed.StatusCode {
	case http.StatusRequestEntityTooLarge:
		return true
	case 0, http.StatusUnauthorized, http.StatusPaymentRequired:
		return false
	}
	if failed.Kind != "" {
		return false
	}
	return failed.StatusCode >= http.StatusInternalServerError || !provider.RetryableStatus(failed.StatusCode)
}
