package internal

import (
	"fmt"

	"github.com/jhalter/go-hotline"
)

// filePathField returns the FieldFilePath for the folder named by path, one name per level.
// It returns an error if a name is too long for the protocol to carry.
func filePathField(path []string) (hotline.Field, error) {
	b, err := hotline.NewFilePath(path...).MarshalBinary()
	if err != nil {
		return hotline.Field{}, fmt.Errorf("cannot send the path to the server: %w", err)
	}
	return hotline.NewField(hotline.FieldFilePath, b), nil
}
