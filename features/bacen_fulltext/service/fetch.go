package service

import (
	"context"
	"errors"
	"fmt"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

var (
	errNotFound = errors.New("both endpoints returned an empty conteudo")
	errNotAPDF  = errors.New("not_a_pdf")
)

// process fetches and stores one document (spec §4.2–§4.4). On failure it
// returns the status to record and the error; persistence errors come back
// wrapped in errPersist.
func (s *Service) process(ctx context.Context, st domain.Settings, runID string, j job, c *counters, warn func(string)) (domain.Status, error) {
	ref, err := domain.RefFromFeedRow(j.src.FeedSlug, j.item.Row)
	if err != nil {
		return domain.StatusError, err
	}
	ref.Changed = j.item.Changed

	// 1. Endpoint by type, with one fallback on an empty conteudo (S07, S10).
	ep, known := domain.EndpointFor(ref.Tipo)
	if !known {
		warn(domain.WarnUnknownTypePrefix + ref.Tipo)
		s.d.Log.Warn("bacen_fulltext: unknown document type", "type", ref.Tipo, "item", ref.ItemKey)
	}
	doc, err := s.d.Content.Fetch(ctx, ep, ref.Tipo, ref.Numero)
	if err == nil && doc == nil {
		ep = ep.Other()
		doc, err = s.d.Content.Fetch(ctx, ep, ref.Tipo, ref.Numero)
	}
	if err != nil {
		return domain.StatusError, endpointErr{ep: ep, err: err}
	}
	if doc == nil { // S12
		return domain.StatusNotFound, errNotFound
	}
	return s.store(ctx, st, runID, j.src, ref, ep, doc, c)
}

// store checks the id, saves the document and, when it has no text, its PDF.
func (s *Service) store(ctx context.Context, st domain.Settings, runID string, src domain.Source, ref domain.DocRef,
	ep domain.Endpoint, doc *domain.Content, c *counters) (domain.Status, error) {

	if !doc.MatchesItem(ref.ItemKey) { // S11
		return domain.StatusIDMismatch, endpointErr{ep: ep, err: fmt.Errorf("got Id %d for item %s", doc.ID, ref.ItemKey)}
	}
	hash, err := doc.Hash()
	if err != nil {
		return domain.StatusError, endpointErr{ep: ep, err: err}
	}
	now := s.d.Clock.Now()
	hasText := doc.HasText(st.MinTextChars)
	file, hasPDF := domain.SelectPDF(domain.ParseDocumentos(doc.Documentos))
	needPDF := !hasText && hasPDF // S19: documents with text never download PDFs

	res, err := s.d.Docs.SaveDocument(ctx, src, ref, output.DocVersion{
		Endpoint: ep, Content: doc, Hash: hash, HasText: hasText, RunID: runID, Now: now,
	}, !needPDF)
	if err != nil {
		return domain.StatusError, errPersist{err}
	}
	c.add(res, false)
	if !needPDF {
		return domain.StatusDone, nil
	}

	// 2. PDF for documents without text (S17, S18, S20).
	body, u, err := s.d.PDFs.Fetch(ctx, ref.ItemKey, file.Name)
	if err != nil {
		return domain.StatusError, endpointErr{ep: ep, err: err}
	}
	if !domain.IsPDF(body) {
		return domain.StatusError, endpointErr{ep: ep, err: errNotAPDF}
	}
	fres, err := s.d.Docs.SaveFile(ctx, src, ref, ep, output.FileVersion{
		File: file, URL: u, Bytes: body, Hash: domain.BytesHash(body), RunID: runID, Now: s.d.Clock.Now(),
	})
	if err != nil {
		return domain.StatusError, errPersist{err}
	}
	c.add(fres, true)
	return domain.StatusPDFOnly, nil
}

func (c *counters) add(r output.SaveResult, file bool) {
	switch {
	case !r.Inserted:
	case file:
		c.files++
	case r.NewVersion:
		c.versions++
	default:
		c.docs++
	}
}
