package graph

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

// maxAvatarSide is generous: the web app sends a crop of 128 by 128 pixels.
const maxAvatarSide = 512

// checkAvatar reads the size of a picture from its first bytes, without decoding
// it. A small file can unpack to hundreds of megabytes in the browser of
// everyone who sees it.
func checkAvatar(data []byte) error {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("the picture must be a JPEG, PNG or GIF")
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxAvatarSide || config.Height > maxAvatarSide {
		return fmt.Errorf("the picture must be at most %d by %d pixels", maxAvatarSide, maxAvatarSide)
	}
	return nil
}
