package templates

import (
	"fmt"
	"net/http"

	"github.com/a-h/templ"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/logutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/webutil"
)

//go:generate go run github.com/a-h/templ/cmd/templ generate
//go:generate go run github.com/a-h/templ/cmd/templ fmt .

type Viewer struct {
	assetPathPrefix webutil.AssetPathPrefix
}

type RequestAwareViewer struct {
	*Viewer
	request *http.Request
}

func New(
	assetPathPrefix webutil.AssetPathPrefix,
) *Viewer {
	return &Viewer{
		assetPathPrefix: assetPathPrefix,
	}
}

func (v *Viewer) assetPath(path string) string {
	return fmt.Sprintf("/assets/%v%v", v.assetPathPrefix, path)
}

// urlWith returns the current URL with the given query parameters replaced.
// Everything else is kept, so filters survive sorting and paging.
func (v *RequestAwareViewer) urlWith(pairs ...string) templ.SafeURL {
	query := v.request.URL.Query()

	for i := 0; i+1 < len(pairs); i += 2 {
		query.Set(pairs[i], pairs[i+1])
	}

	return templ.SafeURL("?" + query.Encode())
}

func (v *RequestAwareViewer) queryValue(key string) string {
	return v.request.URL.Query().Get(key)
}

func (v *Viewer) WithRequest(r *http.Request) *RequestAwareViewer {
	return &RequestAwareViewer{
		Viewer:  v,
		request: r,
	}
}

func View(status int, node templ.Component) webutil.Response {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)

		err := node.Render(r.Context(), w)
		if err != nil {
			logutil.Get(r.Context()).Error("failed to render templ component", "error", err)
		}
	}
}
