// Package roomimage checks untrusted output before it enters a room.
package roomimage

import (
	"bytes"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"
)

// Its base64 representation fits the existing 8 MiB long-reply envelope.
const MaxBytes = 6 << 20

type Info struct {
	MIME   string `json:"mime"`
	Bytes  int    `json:"bytes"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

var ErrInvalid = errors.New("图片格式、尺寸或大小不受支持")

func Inspect(data []byte) (*Info, error) {
	if len(data) == 0 || len(data) > MaxBytes {
		return nil, ErrInvalid
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg" && format != "webp") || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 16<<20 {
		return nil, ErrInvalid
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return nil, ErrInvalid
	}
	return &Info{MIME: "image/" + format, Bytes: len(data), Width: cfg.Width, Height: cfg.Height}, nil
}
