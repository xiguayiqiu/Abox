package img

import (
	"abox/internal/i18n"
	"compress/gzip"
	"io"
	"os"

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
	return nil, i18n.Errorf("未知归档格式 %s", "unknown archive format %s", kind)
}

// zstdWrapper 让解码器满足 io.Closer，用完统一释放。
type zstdWrapper struct{ zr *zstd.Decoder }

func (z *zstdWrapper) Read(p []byte) (int, error) { return z.zr.Read(p) }

func (z *zstdWrapper) Close() error { z.zr.Close(); return nil }

// OpenArchive 识别归档压缩格式并返回解压后的读取器与格式名。
// 调用方负责关闭传入的 *os.File；返回的 ReadCloser 只释放解码器自身资源。
func OpenArchive(f *os.File) (io.ReadCloser, string, error) {
	kind, err := detectKind(f)
	if err != nil {
		return nil, "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	r, err := openReader(f, kind)
	if err != nil {
		return nil, "", err
	}
	if c, ok := r.(io.Closer); ok {
		return &archiveReadCloser{Reader: r, closer: c}, kind, nil
	}
	return io.NopCloser(r), kind, nil
}

type archiveReadCloser struct {
	io.Reader
	closer io.Closer
}

func (a *archiveReadCloser) Close() error { return a.closer.Close() }
