package changefeed_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/adapter/output/changefeed"
	"bacen/features/bacen_fulltext/adapter/output/internal/httptestutil"
	"bacen/features/bacen_fulltext/port/output"
)

// fakeSearch serves the captured change-feed pages and checks the query.
func fakeSearch(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		assert.Equal(t, "ContentType:normativo", q.Get("querytext"))
		assert.Equal(t, "LastModifiedTime:descending", q.Get("sortlist"))
		var src string
		for _, s := range []string{"atosecomunicados", "normativos"} {
			if f, _ := changefeed.Filter(s); f == q.Get("refinementfilters") {
				src = s
			}
		}
		switch q.Get("startrow") {
		case "0", "50":
			b, err := os.ReadFile("../testdata/changefeed/" + src + "_start" + q.Get("startrow") + ".json")
			require.NoError(t, err)
			_, _ = w.Write(b)
		case "100":
			_, _ = w.Write([]byte(`{"TotalRows":100,"RowCount":0,"Rows":[]}`))
		case "7":
			_, _ = w.Write([]byte(`{"Rows":[{"listItemId":"1"},{"title":"no id"}]}`))
		case "8":
			_, _ = w.Write([]byte(`not json`))
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fixtureKeys(t *testing.T, file string) []string {
	t.Helper()
	b, err := os.ReadFile("../testdata/changefeed/" + file)
	require.NoError(t, err)
	var r struct {
		Rows []struct {
			ListItemID string `json:"listItemId"`
		}
	}
	require.NoError(t, json.Unmarshal(b, &r))
	var out []string
	for _, row := range r.Rows {
		out = append(out, row.ListItemID)
	}
	return out
}

func TestPage_S21_OrderedKeys(t *testing.T) {
	srv := fakeSearch(t)
	f := changefeed.NewWithBase(&httptestutil.Getter{}, srv.URL)
	for _, src := range []string{"atosecomunicados", "normativos"} {
		for _, start := range []int{0, 50} {
			keys, err := f.Page(context.Background(), src, start, 50)
			require.NoError(t, err)
			want := fixtureKeys(t, src+"_start"+map[int]string{0: "0", 50: "50"}[start]+".json")
			assert.Equal(t, want, keys, "%s start %d keeps BCB's order", src, start)
		}
	}
	keys, err := f.Page(context.Background(), "normativos", 100, 50)
	require.NoError(t, err)
	assert.Empty(t, keys, "end of listing")
}

func TestPage_Errors(t *testing.T) {
	srv := fakeSearch(t)
	f := changefeed.NewWithBase(&httptestutil.Getter{}, srv.URL)
	ctx := context.Background()
	var fe *output.FetchError

	_, err := f.Page(ctx, "normativos", 7, 50)
	require.True(t, errors.As(err, &fe))
	assert.Contains(t, fe.Error(), "listItemId")

	_, err = f.Page(ctx, "normativos", 8, 50)
	require.True(t, errors.As(err, &fe))

	_, err = f.Page(ctx, "normativos", 9, 50)
	require.True(t, errors.As(err, &fe))
	assert.Equal(t, 503, fe.Status)

	_, err = f.Page(ctx, "noticias", 0, 50)
	assert.Error(t, err)
	_, err = f.Page(ctx, "normativos", -1, 50)
	assert.Error(t, err)
	_, err = f.Page(ctx, "normativos", 0, 0)
	assert.Error(t, err)
}

func TestURL(t *testing.T) {
	u, err := changefeed.New(&httptestutil.Getter{}).URL("atosecomunicados", 50, 50)
	require.NoError(t, err)
	assert.Contains(t, u, changefeed.SearchURL+"?")
	assert.Contains(t, u, "sortlist=LastModifiedTime%3Adescending")
	assert.Contains(t, u, "startrow=50")
	assert.Contains(t, u, "rowlimit=50")
	f, ok := changefeed.Filter("normativos")
	require.True(t, ok)
	assert.Contains(t, f, "not(or(")
}
