// Package pdftext extracts the text of DOU page PDFs with PDFium compiled to
// WebAssembly (github.com/klippa-app/go-pdfium/webassembly, run by wazero):
// pure Go, no cgo and no system library. The DOU pages keep their text inside
// Form XObjects, which simpler pure-Go readers skip (plan §1).
package pdftext

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
)

// Extractor implements output.TextExtractor. One PDFium instance is started on
// first use (~1 s) and reused; calls are serialised.
type Extractor struct {
	mu   sync.Mutex
	pool pdfium.Pool
	inst pdfium.Pdfium
}

// New returns an Extractor; PDFium starts on the first call.
func New() *Extractor { return &Extractor{} }

func (e *Extractor) instance() (pdfium.Pdfium, error) {
	if e.inst != nil {
		return e.inst, nil
	}
	pool, err := webassembly.Init(webassembly.Config{MinIdle: 1, MaxIdle: 1, MaxTotal: 1})
	if err != nil {
		return nil, fmt.Errorf("start pdfium: %w", err)
	}
	inst, err := pool.GetInstance(time.Minute)
	if err != nil {
		_ = pool.Close()
		return nil, fmt.Errorf("pdfium instance: %w", err)
	}
	e.pool, e.inst = pool, inst
	return inst, nil
}

// Text returns the text of every page of a PDF, pages separated by a form feed.
func (e *Extractor) Text(pdf []byte) (string, error) {
	if len(pdf) == 0 {
		return "", errors.New("empty pdf")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	inst, err := e.instance()
	if err != nil {
		return "", err
	}
	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &pdf})
	if err != nil {
		return "", fmt.Errorf("open pdf: %w", err)
	}
	defer func() { _, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document}) }()
	n, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return "", fmt.Errorf("page count: %w", err)
	}
	var out []byte
	for i := 0; i < n.PageCount; i++ {
		res, err := inst.GetPageText(&requests.GetPageText{Page: requests.Page{
			ByIndex: &requests.PageByIndex{Document: doc.Document, Index: i}}})
		if err != nil {
			return "", fmt.Errorf("page %d text: %w", i+1, err)
		}
		if i > 0 {
			out = append(out, '\f')
		}
		out = append(out, res.Text...)
	}
	return string(out), nil
}

// Close stops PDFium.
func (e *Extractor) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.inst == nil {
		return nil
	}
	_ = e.inst.Close()
	err := e.pool.Close()
	e.inst, e.pool = nil, nil
	return err
}
