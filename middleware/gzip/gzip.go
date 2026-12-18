package gzip

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"
)

// Option configures gzip middleware.
type Option func(*options)

type options struct {
	level int

	minLength int

	excludedExtensions []string

	excludedPaths []string
}

// WithLevel accepts gzip.HuffmanOnly through gzip.BestCompression. Invalid levels use gzip.DefaultCompression.
func WithLevel(level int) Option {
	return func(o *options) {
		o.level = level
	}
}

// WithMinLength sets the compression threshold in bytes. Nonpositive values use 1024.
func WithMinLength(length int) Option {
	return func(o *options) {
		o.minLength = length
	}
}

// WithExcludedExtensions sets the file extensions to exclude
func WithExcludedExtensions(extensions []string) Option {
	return func(o *options) {
		o.excludedExtensions = extensions
	}
}

// WithExcludedPaths sets the URL paths to exclude
func WithExcludedPaths(paths []string) Option {
	return func(o *options) {
		o.excludedPaths = paths
	}
}

type gzipResponseWriter struct {
	http.ResponseWriter
	pool           *sync.Pool
	writer         *gzip.Writer
	wroteHeader    bool
	headersSent    bool
	minLength      int
	buffer         []byte
	shouldCompress *bool // Use pointer to track uninitialized state
}

// Unwrap returns the underlying http.ResponseWriter for http.ResponseController.
func (w *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func newGzipResponseWriter(w http.ResponseWriter, pool *sync.Pool, minLength int) *gzipResponseWriter {
	gw := pool.Get().(*gzip.Writer)
	gw.Reset(w)

	return &gzipResponseWriter{
		ResponseWriter: w,
		pool:           pool,
		writer:         gw,
		minLength:      minLength,
		buffer:         make([]byte, 0, minLength),
		shouldCompress: nil,
	}
}

// WriteHeader implements http.ResponseWriter
func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true

	// Don't compress if status code indicates no body
	if code == http.StatusNoContent || code == http.StatusNotModified {
		compress := false
		w.shouldCompress = &compress
	}

	if w.shouldCompress == nil {
		compress := len(w.buffer) >= w.minLength
		w.shouldCompress = &compress
	}

	if *w.shouldCompress {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Del("Content-Length")
		w.Header().Add("Vary", "Accept-Encoding")
	}

	w.headersSent = true
	w.ResponseWriter.WriteHeader(code)
}

// Write implements http.ResponseWriter
func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	if !w.headersSent {
		// Delay headers until the buffered size determines Content-Encoding.
		if w.shouldCompress == nil && len(w.buffer)+len(b) < w.minLength {
			w.buffer = append(w.buffer, b...)
			return len(b), nil
		}

		if w.shouldCompress == nil {
			totalLength := len(w.buffer) + len(b)
			compress := totalLength >= w.minLength
			w.shouldCompress = &compress
		}

		if !w.wroteHeader {
			w.WriteHeader(http.StatusOK)
		}
	}

	if !*w.shouldCompress {
		if len(w.buffer) > 0 {
			if _, err := w.ResponseWriter.Write(w.buffer); err != nil {
				return 0, err
			}
			w.buffer = nil
		}
		return w.ResponseWriter.Write(b)
	}

	if len(w.buffer) > 0 {
		if _, err := w.writer.Write(w.buffer); err != nil {
			return 0, err
		}
		w.buffer = nil
	}

	return w.writer.Write(b)
}

// Close closes the gzip writer and returns it to the pool
func (w *gzipResponseWriter) Close() error {
	if w.shouldCompress == nil && len(w.buffer) > 0 {
		compress := len(w.buffer) >= w.minLength
		w.shouldCompress = &compress

		if !w.wroteHeader {
			w.WriteHeader(http.StatusOK)
		}
	}

	if len(w.buffer) > 0 {
		if *w.shouldCompress {
			if _, err := w.writer.Write(w.buffer); err != nil {
				return err
			}
		} else {
			if _, err := w.ResponseWriter.Write(w.buffer); err != nil {
				return err
			}
		}
		w.buffer = nil
	}

	if w.shouldCompress != nil && *w.shouldCompress {
		if err := w.writer.Close(); err != nil {
			return err
		}
	}

	w.pool.Put(w.writer)
	return nil
}

// New returns gzip middleware with optional configuration.
func New(opts ...Option) func(http.Handler) http.Handler {
	o := &options{
		level:     gzip.DefaultCompression,
		minLength: 1024,
		excludedExtensions: []string{
			".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg",
			".zip", ".gz", ".tar", ".rar", ".7z",
			".mp4", ".avi", ".mov", ".mp3", ".wav",
			".pdf",
		},
	}

	for _, opt := range opts {
		opt(o)
	}

	if o.level < gzip.HuffmanOnly || o.level > gzip.BestCompression {
		o.level = gzip.DefaultCompression
	}
	if o.minLength <= 0 {
		o.minLength = 1024
	}

	level := o.level
	writerPool := &sync.Pool{
		New: func() any {
			w, _ := gzip.NewWriterLevel(io.Discard, level)
			return w
		},
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				next.ServeHTTP(w, r)
				return
			}

			for _, path := range o.excludedPaths {
				if strings.HasPrefix(r.URL.Path, path) {
					next.ServeHTTP(w, r)
					return
				}
			}

			for _, ext := range o.excludedExtensions {
				if strings.HasSuffix(r.URL.Path, ext) {
					next.ServeHTTP(w, r)
					return
				}
			}

			gzw := newGzipResponseWriter(w, writerPool, o.minLength)
			defer func() { _ = gzw.Close() }()

			next.ServeHTTP(gzw, r)
		})
	}
}
