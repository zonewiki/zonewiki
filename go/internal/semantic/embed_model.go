// The model's embedder: its tokenizer and internal/encoder, the vectors
// pooled, and its files' download (the package's one use of net/http).

package semantic

// The model, run by Zonewiki itself (internal/encoder: the model's network
// in Go, on the weights in its safetensors file), with its tokenizer
// (internal/tokenizer). Nothing else is loaded: no runtime, no library.
// Until 2026-11 onnxruntime ran it; the vectors are the same to seven
// digits (a cosine of 0.9999999 and more between the two), so a cache from
// then stays valid.
//
// Where its files are missing, they are downloaded (downloadModel): an HTTP
// client for the model's files, the package's one use of net/http.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"
	"zonewiki/internal/encoder"
	"zonewiki/internal/tokenizer"
)

// The model's recipe: at most 512 tokens a text, the token vectors
// averaged, then normalised; queries and passages alike, no prefixes.
const (
	maxTokens = 512
	embedDim  = 768
)

type modelEmbedder struct {
	folder string

	loading chan struct{} // held (sent into) by who loads the model: a lock whose wait can end
	tok     *tokenizer.Tokenizer
	model   *encoder.Model
}

// NewModelEmbedder: the model in folder, loaded on first use (under a
// second); downloaded first when its files are missing (a local run; the
// image has them).
func NewModelEmbedder(folder string) Embedder {
	return &modelEmbedder{folder: folder, loading: make(chan struct{}, 1)}
}

// Name is what the cache file is kept under: the name it had when
// fastembed ran the model, whose vectors these are (to seven digits), so a
// cache stays valid.
func (e *modelEmbedder) Name() string { return "fastembed:" + defaultModel }

// ModelName: the model's own name, which the similarity floors are kept
// by.
func (e *modelEmbedder) ModelName() string { return defaultModel }

// load: the tokenizer and the model, read and where missing downloaded
// once; an error once ctx ends in the download, or in the wait for
// another's.
func (e *modelEmbedder) load(ctx context.Context) (*tokenizer.Tokenizer, *encoder.Model, error) {
	select {
	case e.loading <- struct{}{}:
		defer func() { <-e.loading }()
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	if e.model != nil {
		return e.tok, e.model, nil
	}
	if !modelPresent(e.folder) {
		Logf("downloading %s to %s", defaultModel, e.folder)
		if err := downloadModel(ctx, e.folder); err != nil {
			return nil, nil, err
		}
	}
	tok, err := tokenizer.Load(filepath.Join(e.folder, "tokenizer.json"), maxTokens)
	if err != nil {
		return nil, nil, err
	}
	model, err := encoder.Load(filepath.Join(e.folder, "model.safetensors"))
	if err != nil {
		return nil, nil, err
	}
	if model.Dim() != embedDim {
		return nil, nil, fmt.Errorf("%s: vectors of %d dimensions, not %d", e.folder, model.Dim(), embedDim)
	}
	if !encoder.Vectorised {
		Logf("built without GOEXPERIMENT=simd: the model runs without vector arithmetic, many times slower")
	}
	e.tok, e.model = tok, model
	return tok, model, nil
}

// EmbedDocs: a vector for each text, the model loaded first where it isn't
// yet (load, which ctx ends); nil for no text, without loading it.
func (e *modelEmbedder) EmbedDocs(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	return e.embed(ctx, texts)
}

// EmbedQuery: a query's vector, made as a passage's is: the model takes no
// prefixes.
func (e *modelEmbedder) EmbedQuery(text string) ([]float32, error) {
	vecs, err := e.embed(context.Background(), []string{text})
	if err != nil {
		return nil, err
	}
	return vecs[0], nil
}

// embed: one unit vector per text. The texts go through the model
// together (the encoder takes as many at a time as fit its memory), each
// on its own tokens: none is padded to another's length.
func (e *modelEmbedder) embed(ctx context.Context, texts []string) ([][]float32, error) {
	tok, model, err := e.load(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([][]int, len(texts))
	for i, t := range texts {
		ids[i] = tok.Encode(t)
	}
	hidden, err := model.HiddenBatch(ids)
	if err != nil {
		return nil, err
	}
	vecs := make([][]float32, len(texts))
	for i, h := range hidden {
		vecs[i] = meanPooled(h, len(ids[i]), embedDim)
	}
	return vecs, nil
}

// meanPooled: the mean of n token vectors of d floats, normalised (a zero
// vector for no tokens).
func meanPooled(h []float32, n, d int) []float32 {
	v := make([]float32, d)
	if n == 0 {
		return v
	}
	sum := make([]float64, d)
	for i := 0; i < n; i++ {
		for j, x := range h[i*d : (i+1)*d] {
			sum[j] += float64(x)
		}
	}
	var sq float64
	for j := range sum {
		sum[j] /= float64(n)
		sq += sum[j] * sum[j]
	}
	norm := math.Sqrt(sq)
	if norm == 0 {
		norm = 1
	}
	for j := range v {
		v[j] = float32(sum[j] / norm)
	}
	return v
}

// modelURL: where a model file is downloaded from (a variable for the tests).
var modelURL = func(name string) string {
	return "https://huggingface.co/" + defaultModel + "/resolve/" + modelRevision + "/" + name
}

// downloadModel fetches the model files the folder doesn't have yet, each
// checked against its hash before it takes its name (a half download or a
// changed file never counts as the model). ctx's end ends it.
func downloadModel(ctx context.Context, folder string) error {
	client := &http.Client{Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 60 * time.Second}}
	for _, f := range modelFiles {
		dest := filepath.Join(folder, f.name)
		if _, err := os.Stat(dest); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o777); err != nil {
			return err
		}
		url := modelURL(f.name)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		tmp := dest + ".part"
		out, err := os.Create(tmp)
		if err != nil {
			resp.Body.Close()
			return err
		}
		digest := sha256.New()
		if resp.StatusCode != http.StatusOK {
			err = fmt.Errorf("%s: %s", url, resp.Status)
		} else {
			_, err = io.Copy(io.MultiWriter(out, digest), resp.Body)
		}
		resp.Body.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if got := hex.EncodeToString(digest.Sum(nil)); err == nil && got != f.sha256 {
			err = fmt.Errorf("%s: SHA-256 %s, expected %s", url, got, f.sha256)
		}
		if err == nil {
			err = os.Rename(tmp, dest)
		}
		if err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return nil
}
