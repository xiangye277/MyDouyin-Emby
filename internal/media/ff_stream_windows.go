//go:build windows

package media

import (
	"context"
)

// openFFStream opens an on-demand video with ffmpeg, or fails so the caller
// falls back to Media Foundation.
func openFFStream(ctx context.Context, source string, opts StreamOptions) (*Live, error) {
	norm, _, err := normalizeLocalSource(source)
	if err != nil {
		return nil, err
	}
	o := opts
	o.LoudnessNorm = false // the engine keeps its own volume
	ff, err := openFFLive(ctx, norm, o, o.MaxWidth)
	if err != nil {
		return nil, err
	}
	l := newLive(nil, nil, true, o)
	l.ff = ff
	return l, nil
}
