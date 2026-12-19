package disc

import (
	"errors"
	"fmt"
	"io"
)

var ErrCorruptMetadata = errors.New("文件系统元数据异常")

type invalidData string

func (e invalidData) Error() string { return string(e) }
func classifyParse(err *error) {
	var invalid invalidData
	if !errors.Is(*err, ErrCorruptMetadata) && (errors.As(*err, &invalid) || errors.Is(*err, io.ErrUnexpectedEOF)) {
		*err = fmt.Errorf("%w：%w", ErrCorruptMetadata, *err)
	}
}
