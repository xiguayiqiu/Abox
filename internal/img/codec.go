package img

import (
	"compress/gzip"
	"fmt"
	"io"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

// openReader 把已定位到起始处的流套上对应解码器。
func openReader(r io.Reader, kind string) (io.Reader, error) {
	switch kind {
	case "tar":
		return r, nil
	case "tar.gz":
		return gzip.NewReader(r)
	case "tar.xz":
		return xz.NewReader(r)
	case "tar.zst":
		zr, err := zstd.NewReader(r)
		if err != nil {
			return nil, err
		}
		return &zstdWrapper{zr}, nil
	}
	return nil, fmt.Errorf("未知归档格式 %s", kind)
}

// zstdWrapper 让解码器满足 io.Closer，用完统一释放。
type zstdWrapper struct{ zr *zstd.Decoder }

func (z *zstdWrapper) Read(p []byte) (int, error) { return z.zr.Read(p) }

func (z *zstdWrapper) Close() error { z.zr.Close(); return nil }
