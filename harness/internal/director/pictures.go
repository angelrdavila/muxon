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
	"sync"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/contextengine"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/session"
)

const (
	// maxPictures is how many pictures of a conversation go to the model. When there are
	// more, only the latest keptPictures stay, so that the start of the conversation does
	// not change with every new one and the provider can keep it in its cache.
	maxPictures  = 4
	keptPictures = 2

	visionLimit = 10 * time.Second
)

// Why a model gets no picture.
const (
	blindModel   = "you can't see pictures"
	goneForever  = "its file was removed or changed"
	refusedReply = "the server takes no pictures, so you can't see them"
)

// Vision remembers which models see pictures. It is safe for concurrent use.
type Vision struct {
	mu sync.Mutex
	// sees has what the providers said, and that a server refused a picture.
	sees map[string]bool
}

// NewVision returns a Vision that knows nothing yet.
func NewVision() *Vision { return &Vision{sees: map[string]bool{}} }

func visionKey(model *config.ModelDef) string { return model.Provider + "\n" + model.Model }

// refuse records that the server of a model takes no pictures.
func (v *Vision) refuse(model *config.ModelDef) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.sees[visionKey(model)] = false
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
// others leave a note. sees is asked only when there is a picture.
func currentPictures(msgs []provider.Message, workspace string, sees func() bool) []provider.Message {
	if !hasPictures(msgs) {
		return msgs
	}
	out := slices.Clone(msgs)
	if !sees() {
		return withoutPictures(out, blindModel)
	}
	count := 0
	for i := range out {
		if slices.ContainsFunc(out[i].Images, func(image provider.Image) bool { return pictureData(workspace, image) == nil }) {
			out[i] = contextengine.WithoutPictures(out[i], goneForever)
		}
		count += len(out[i].Images)
	}
	if count <= maxPictures {
		return out
	}
	for i := range out {
		if count > keptPictures {
			count -= len(out[i].Images)
			out[i] = contextengine.WithoutPictures(out[i], contextengine.OldPicture)
		}
	}
	return out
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
	// refused is called when a request only worked without its pictures. From then on, blind
	// is set and no request has any.
	refused func(error)
	blind   bool
}

func (p *pictureProvider) load(req provider.Request) provider.Request {
	req.Messages = slices.Clone(req.Messages)
	for i, msg := range req.Messages {
		images := slices.Clone(msg.Images)
		for j := range images {
			images[j].Data = pictureData(p.workspace, images[j])
		}
		req.Messages[i].Images = images
	}
	return req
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
	if ctx.Err() != nil || !mayRefusePictures(err) {
		return resp, err
	}
	if req.OnDelta != nil {
		req.OnDelta(provider.Delta{Reset: true})
	}
	req.Messages = withoutPictures(req.Messages, refusedReply)
	resp, again := p.base.Complete(ctx, req)
	if again == nil {
		p.blind = true
		p.refused(err)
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
