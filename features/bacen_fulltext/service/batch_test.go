package service_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

const outras, normativo = domain.EndpointOutrasNormas, domain.EndpointNormativo

func TestBootstrap_S01(t *testing.T) {
	h := newHarness(t)
	require.NoError(t, h.svc.Bootstrap(context.Background()))
	assert.Equal(t, []string{"atosecomunicados", "normativos"}, h.st.ensured)
	assert.Equal(t, []string{"atosecomunicados", "normativos"}, h.st.contracts)
	assert.Equal(t, 2, h.st.viewSources, "ft_documentos covers every source (A24)")

	h.st.contractErr = errors.New("feed table rss_normativos is missing columns link")
	assert.ErrorContains(t, h.svc.Bootstrap(context.Background()), "missing columns link")
}

func TestRunBatch_S02_Disabled(t *testing.T) {
	h := newHarness(t)
	h.st.settings[domain.SettingEnabled] = "0"
	h.queue("atosecomunicados", "136856", "Comunicado", "46447", "DEPIN", 3, t0)
	res, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Empty(t, res.RunID)
	assert.Empty(t, h.st.pendingCalls)
	assert.Empty(t, h.content.calls)
}

func TestRunBatch_NothingPendingStartsNoRun(t *testing.T) {
	h := newHarness(t)
	res, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Empty(t, res.RunID)
	assert.Empty(t, h.st.started)
}

func TestRunBatch_S03_S13_StoresNewDocument(t *testing.T) {
	h := newHarness(t)
	doc := fixture(t, "comunicado_46447.json")
	h.serve(outras, "Comunicado", "46447", doc)
	h.queue("atosecomunicados", "136856", "Comunicado", "46447", "DEPIN", 3, t0)

	res, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	require.Len(t, h.st.saves, 1)
	s := h.st.saves[0]
	assert.Equal(t, "atosecomunicados", s.Src)
	assert.Equal(t, "136856", s.Ref.ItemKey)
	assert.Equal(t, "src-136856", s.Ref.SourceHash, "state answers the feed row's hash")
	assert.True(t, s.Finalize)
	assert.True(t, s.V.HasText)
	assert.Equal(t, outras, s.V.Endpoint)
	want, _ := doc.Hash()
	assert.Equal(t, want, s.V.Hash)
	assert.Equal(t, res.RunID, s.V.RunID)

	run := h.onlyRun(t)
	assert.Equal(t, domain.RunOK, run.Status)
	assert.Equal(t, 1, run.DocsInserted)
	assert.Equal(t, 1, run.Summary.Counts[domain.StatusDone])
	assert.Equal(t, []string{domain.RunKindBatch}, h.st.started)
}

func TestRunBatch_S04_MergesSourcesByTierThenNewest(t *testing.T) {
	h := newHarness(t)
	h.queue("atosecomunicados", "1", "Comunicado", "1", "DEORF", 1, t0.AddDate(-27, 0, 0))
	h.queue("atosecomunicados", "2", "Comunicado", "2", "DEMAB", 3, t0)
	h.queue("normativos", "3", "Resolução BCB", "3", "DINOR", 2, t0.AddDate(0, 0, -1))
	h.queue("normativos", "4", "Resolução BCB", "4", "DINOR", 0, t0.AddDate(-3, 0, 0)) // changed
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{
		"exibenormativo|Resolução BCB|4", "exibeoutrasnormas|Resolução BCB|4", // changed first (not served: fallback)
		"exibeoutrasnormas|Comunicado|1", "exibenormativo|Comunicado|1",
		"exibenormativo|Resolução BCB|3", "exibeoutrasnormas|Resolução BCB|3",
		"exibeoutrasnormas|Comunicado|2", "exibenormativo|Comunicado|2",
	}, h.content.calls)
}

func TestRunBatch_S05_BatchSize(t *testing.T) {
	h := newHarness(t)
	h.st.settings[domain.SettingBatchSize] = "50"
	for i := 0; i < 70; i++ {
		h.queue("atosecomunicados", fmt.Sprint(1000+i), "Comunicado", fmt.Sprint(i), "DEMAB", 3, t0.Add(-time.Duration(i)*time.Minute))
		h.queue("normativos", fmt.Sprint(5000+i), "Resolução", fmt.Sprint(i), "DINOR", 2, t0)
	}
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 50, h.onlyRun(t).Summary.Seen())
	for _, p := range h.st.pendingCalls {
		assert.Equal(t, 50, p.Limit)
		assert.Equal(t, domain.DefaultSettings().PriorityDepartments, p.Priority)
	}
	assert.Equal(t, 50, h.st.runs["run-1"].Summary.Counts[domain.StatusNotFound], "all 50 normativos (tier 2) first")
}

func TestRunBatch_S06_CancelStopsBetweenDocumentsAndRecordsTheRun(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 10; i++ {
		key := fmt.Sprint(136000 + i)
		h.serve(outras, "Comunicado", key, &domain.Content{ID: int64(136000 + i), Raw: []byte(`{"Id":1}`), Texto: "<p>" + key + " texto integral suficiente para contar</p>"})
		h.queue("atosecomunicados", key, "Comunicado", key, "DEMAB", 3, t0.Add(-time.Duration(i)*time.Minute))
	}
	h.content.cancelAfter, h.content.cancel = 3, cancel
	_, err := h.svc.RunBatch(ctx)
	require.NoError(t, err)
	assert.Len(t, h.content.calls, 3)
	assert.Equal(t, 3, h.onlyRun(t).Summary.Seen(), "the run is finished even after cancellation")
	assert.Contains(t, h.onlyRun(t).Summary.Warnings, domain.WarnInterrupted)
	assert.Equal(t, domain.RunOK, h.onlyRun(t).Status)
}

// Found in the live smoke run: a shutdown during a request or a save must
// not be recorded as a failure of the document nor as a failed run.
func TestRunBatch_CancelDuringFetchIsNotAFailure(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.serve(outras, "Comunicado", "46447", fixture(t, "comunicado_46447.json"))
	h.queue("atosecomunicados", "136856", "Comunicado", "46447", "DEPIN", 3, t0)
	h.queue("atosecomunicados", "136857", "Comunicado", "46448", "DEPIN", 3, t0.Add(-time.Minute))
	h.content.errs["exibeoutrasnormas|Comunicado|46448"] = context.Canceled
	h.content.cancelAfter, h.content.cancel = 2, cancel

	_, err := h.svc.RunBatch(ctx)
	require.NoError(t, err)
	assert.Empty(t, h.st.failures, "the interrupted document keeps its previous state")
	run := h.onlyRun(t)
	assert.Equal(t, domain.RunOK, run.Status)
	assert.Contains(t, run.Summary.Warnings, domain.WarnInterrupted)
	assert.Equal(t, 1, run.DocsInserted)
}

func TestRunBatch_S07_S09_EndpointByTypeAndAtomRows(t *testing.T) {
	h := newHarness(t)
	h.serve(outras, "Decisão Conjunta", "20", fixture(t, "decisao_conjunta_20.json"))
	h.queue("normativos", "119008", "Decisão Conjunta", "20", "DENOR", 2, t0)
	h.serve(normativo, "Resolução BCB", "613", fixture(t, "resolucao_bcb_613.json"))
	h.st.pending["normativos"] = append(h.st.pending["normativos"], output.QueueItem{Tier: 2, Row: domain.FeedRow{
		ItemKey: "53066", ContentHash: "a", RawFormat: domain.RawFormatAtom, Raw: "<entry/>",
		Link: "https://www.bcb.gov.br//estabilidadefinanceira/exibenormativo?tipo=Resolu%C3%A7%C3%A3o%20BCB&numero=613",
	}})
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"exibeoutrasnormas|Decisão Conjunta|20", "exibenormativo|Resolução BCB|613"}, h.content.calls)
	assert.Len(t, h.st.saves, 2)
	assert.Empty(t, h.st.failures)
}

func TestRunBatch_S10_UnknownTypeFallsBackAndWarns(t *testing.T) {
	h := newHarness(t)
	doc := fixture(t, "comunicado_46447.json")
	h.serve(outras, "Resolução Nova", "1", doc)
	h.queue("normativos", "136856", "Resolução Nova", "1", "DINOR", 2, t0)
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"exibenormativo|Resolução Nova|1", "exibeoutrasnormas|Resolução Nova|1"}, h.content.calls)
	require.Len(t, h.st.saves, 1)
	assert.Equal(t, outras, h.st.saves[0].V.Endpoint)
	assert.Contains(t, h.onlyRun(t).Summary.Warnings, "unknown_type:Resolução Nova")
}

func TestRunBatch_S11_IDMismatch(t *testing.T) {
	h := newHarness(t)
	h.serve(outras, "Comunicado", "46335", fixture(t, "comunicado_46447.json")) // Id 136856
	h.queue("atosecomunicados", "136740", "Comunicado", "46335", "DEORF", 1, t0)
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Empty(t, h.st.saves)
	require.Len(t, h.st.failures, 1)
	f := h.st.failures[0]
	assert.Equal(t, domain.StatusIDMismatch, f.F.Status)
	assert.Equal(t, outras, f.F.Endpoint)
	assert.Contains(t, f.F.Error, "136856")
	assert.Equal(t, 168, f.F.RetryMaxHours)
}

func TestRunBatch_S12_NotFoundOnBothEndpoints(t *testing.T) {
	h := newHarness(t)
	h.queue("normativos", "40000", "Circular", "9999", "DENOR", 2, t0)
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Len(t, h.content.calls, 2)
	require.Len(t, h.st.failures, 1)
	assert.Equal(t, domain.StatusNotFound, h.st.failures[0].F.Status)
	run := h.onlyRun(t)
	assert.Equal(t, domain.RunError, run.Status)
	assert.Equal(t, "40000", run.Summary.Errors[0].ItemKey)
}

func TestRunBatch_S14_S15_VersionCounters(t *testing.T) {
	h := newHarness(t)
	v4 := fixture(t, "resolucao_bcb_609.json")
	h.serve(normativo, "Resolução BCB", "609", v4)
	h.queue("normativos", "53057", "Resolução BCB", "609", "DINOR", 2, t0)
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	_, err = h.svc.RunBatch(context.Background()) // identical
	require.NoError(t, err)
	v5, err := domain.DecodeContent([]byte(`{"conteudo":[{"Id":53057,"Tipo":"Resolução BCB","Texto":"<p>texto da versão nova da resolução, alterada</p>","VersaoNormativo":2.0}]}`))
	require.NoError(t, err)
	h.serve(normativo, "Resolução BCB", "609", v5)
	_, err = h.svc.RunBatch(context.Background())
	require.NoError(t, err)

	assert.Equal(t, 1, h.st.runs["run-1"].DocsInserted)
	assert.Equal(t, 0, h.st.runs["run-2"].DocsInserted+h.st.runs["run-2"].VersionsInserted, "S14")
	assert.Equal(t, 1, h.st.runs["run-3"].VersionsInserted, "S15")
}

func TestRunBatch_S16_ChangedDocumentKeepsItsFlag(t *testing.T) {
	h := newHarness(t)
	h.serve(normativo, "Resolução CMN", "5350", fixture(t, "resolucao_cmn_5350.json"))
	h.queue("normativos", "53055", "Resolução CMN", "5350", "DINOR", 0, t0)
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	require.Len(t, h.st.saves, 1)
	assert.True(t, h.st.saves[0].Ref.Changed)
}

func TestRunBatch_S17_DocumentWithoutTextGetsLatestPDF(t *testing.T) {
	h := newHarness(t)
	pdf, err := os.ReadFile("../adapter/output/testdata/pdf/C_Circ_2038_v2_L.pdf")
	require.NoError(t, err)
	h.serve(normativo, "Carta Circular", "2038", fixture(t, "carta_circular_2038.json"))
	h.pdf.files["39798|C_Circ_2038_v2_L.pdf"] = pdf
	h.queue("normativos", "39798", "Carta Circular", "2038", "DEPEC", 2, t0)

	_, err = h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	require.Len(t, h.st.saves, 1)
	assert.False(t, h.st.saves[0].Finalize, "state is finalised with the file")
	assert.False(t, h.st.saves[0].V.HasText)
	assert.Equal(t, []string{"39798|C_Circ_2038_v2_L.pdf"}, h.pdf.calls)
	require.Len(t, h.st.files, 1)
	f := h.st.files[0]
	assert.Equal(t, domain.PDFFile{Name: "C_Circ_2038_v2_L.pdf", Version: 2, Variant: "L"}, f.V.File)
	assert.Equal(t, domain.BytesHash(pdf), f.V.Hash)
	assert.Equal(t, normativo, f.Ep)
	run := h.onlyRun(t)
	assert.Equal(t, 1, run.Summary.Counts[domain.StatusPDFOnly])
	assert.Equal(t, 1, run.FilesInserted)
	assert.Equal(t, domain.RunOK, run.Status)
}

func TestRunBatch_S19_DocumentsWithTextDoNotDownloadPDFs(t *testing.T) {
	h := newHarness(t)
	h.serve(normativo, "Circular", "4038", fixture(t, "circular_4038.json")) // has text and 5 PDFs
	h.queue("normativos", "51105", "Circular", "4038", "DENOR", 2, t0)
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Empty(t, h.pdf.calls)
	assert.True(t, h.st.saves[0].Finalize)
}

func TestRunBatch_S20_NonPDFIsRejected(t *testing.T) {
	h := newHarness(t)
	h.serve(normativo, "Carta Circular", "2038", fixture(t, "carta_circular_2038.json"))
	h.pdf.files["39798|C_Circ_2038_v2_L.pdf"] = []byte("<!DOCTYPE html><html>erro</html>")
	h.queue("normativos", "39798", "Carta Circular", "2038", "DEPEC", 2, t0)
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Empty(t, h.st.files)
	require.Len(t, h.st.failures, 1)
	assert.Equal(t, domain.StatusError, h.st.failures[0].F.Status)
	assert.Equal(t, "not_a_pdf", h.st.failures[0].F.Error)
}

func TestRunBatch_HTTPErrorsAreRecordedAndTheBatchGoesOn(t *testing.T) { // S23
	h := newHarness(t)
	h.content.errs["exibeoutrasnormas|Comunicado|1"] = &output.FetchError{URL: "u", Status: 500, Err: errors.New("boom")}
	h.serve(outras, "Comunicado", "46447", fixture(t, "comunicado_46447.json"))
	h.queue("atosecomunicados", "100", "Comunicado", "1", "DEORF", 1, t0)
	h.queue("atosecomunicados", "136856", "Comunicado", "46447", "DEMAB", 3, t0)
	h.pdf.err = &output.FetchError{URL: "p", Status: 503}
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	require.Len(t, h.st.failures, 1)
	assert.Equal(t, 500, h.st.failures[0].F.HTTPStatus)
	assert.Equal(t, outras, h.st.failures[0].F.Endpoint)
	assert.Len(t, h.st.saves, 1)
	assert.Equal(t, domain.RunPartial, h.onlyRun(t).Status)
}

func TestRunBatch_UnusableFeedRowIsRecorded(t *testing.T) {
	h := newHarness(t)
	h.st.pending["normativos"] = []output.QueueItem{{Tier: 2, Row: domain.FeedRow{ItemKey: "9", ContentHash: "x", RawFormat: domain.RawFormatJSON, Raw: `{}`}}}
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	require.Len(t, h.st.failures, 1)
	assert.Equal(t, "9", h.st.failures[0].Ref.ItemKey)
	assert.Equal(t, "x", h.st.failures[0].Ref.SourceHash)
	assert.Empty(t, h.content.calls)
}

func TestRunBatch_PersistenceErrorAbortsTheBatch(t *testing.T) {
	h := newHarness(t)
	h.st.saveErr = errors.New("disk full")
	for i := 0; i < 3; i++ {
		key := fmt.Sprint(136000 + i)
		h.serve(outras, "Comunicado", key, &domain.Content{ID: int64(136000 + i), Raw: []byte(`{"Id":1}`), Texto: "<p>texto integral do comunicado, longo o bastante</p>"})
		h.queue("atosecomunicados", key, "Comunicado", key, "DEMAB", 3, t0)
	}
	_, err := h.svc.RunBatch(context.Background())
	assert.ErrorContains(t, err, "disk full")
	assert.Len(t, h.content.calls, 1)
	assert.Equal(t, domain.RunError, h.onlyRun(t).Status)
}

func TestRunBatch_RefreshOnlyBatchIsARefreshRun(t *testing.T) {
	h := newHarness(t)
	h.serve(normativo, "Resolução BCB", "609", fixture(t, "resolucao_bcb_609.json"))
	h.queue("normativos", "53057", "Resolução BCB", "609", "DINOR", domain.TierRefresh, t0)
	_, err := h.svc.RunBatch(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{domain.RunKindRefresh}, h.st.started)
}
