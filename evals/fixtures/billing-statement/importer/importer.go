// Package importer reads gateway exports.
package importer

import (
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"example.com/billing/event"
)

var columns = []string{"source", "event_id", "customer", "invoice", "kind", "amount", "at"}

// ReadCSV parses one export. It fails on the first invalid line.
func ReadCSV(r io.Reader) ([]event.Event, error) {
	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	if !slices.Equal(header, columns) {
		return nil, fmt.Errorf("header is %v, want %v", header, columns)
	}
	var events []event.Event
	for {
		record, err := reader.Read()
		if err == io.EOF {
			return events, nil
		}
		if err != nil {
			return nil, err
		}
		line, _ := reader.FieldPos(0)
		e, err := parseRecord(record)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		events = append(events, e)
	}
}

func parseRecord(record []string) (event.Event, error) {
	cents, err := parseCents(record[5])
	if err != nil {
		return event.Event{}, err
	}
	at, err := time.Parse(time.RFC3339, record[6])
	if err != nil {
		return event.Event{}, fmt.Errorf("time %q: %w", record[6], err)
	}
	e := event.Event{
		Source:   record[0],
		ID:       record[1],
		Customer: record[2],
		Invoice:  record[3],
		Kind:     event.Kind(record[4]),
		Cents:    cents,
		At:       at.UTC(),
	}
	return e, e.Validate()
}

func parseCents(amount string) (int64, error) {
	whole, fraction, _ := strings.Cut(amount, ".")
	if len(fraction) > 2 {
		return 0, fmt.Errorf("amount %q has more than two decimals", amount)
	}
	fraction += strings.Repeat("0", 2-len(fraction))
	cents, err := strconv.ParseInt(whole+fraction, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("amount %q is not a number", amount)
	}
	return cents, nil
}
