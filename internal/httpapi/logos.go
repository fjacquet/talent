package httpapi

import (
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/logo"
)

// maxImageBody takes a picture of 512 KB in base64.
const maxImageBody = 700 << 10

// putLogo searches a site or takes an image. The network is reached outside any transaction, and only
// for who may change the logo. Nothing here logs the site.
func (a *api) putLogo(of entries.LogoOf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Before the body is read: what waits here holds memory.
		select {
		case a.puts <- struct{}{}:
			defer func() { <-a.puts }()
		default:
			WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var body struct {
			Site  *string `json:"site"`
			Image []byte  `json:"image"`
		}
		if !decodeUpTo(w, r, &body, maxImageBody) {
			return
		}
		if (body.Site == nil) == (body.Image == nil) {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", "")
			return
		}
		who := membership(r).who
		if err := a.ledger.Entries.MayChangeLogo(r.Context(), who, of, id); err != nil {
			a.fail(w, err)
			return
		}
		var site string
		var image []byte
		var err error
		if body.Site == nil {
			if a.uploads.OnLimit(w, r, who.User.String()) {
				WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
				return
			}
			image, err = logo.Render(r.Context(), body.Image)
		} else if site, err = logo.Site(*body.Site); err == nil {
			if a.searches.OnLimit(w, r, who.User.String()) {
				WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
				return
			}
			// Every failure of a search says the same: its cause would tell what a name leads to.
			if image, err = a.find(r.Context(), site); err != nil {
				err = logo.ErrNotFound
			}
		}
		if err != nil {
			// The refusals of the package are their own codes; anything else is a failure.
			switch err {
			case logo.ErrBusy:
				WriteProblem(w, http.StatusTooManyRequests, err.Error(), "")
			case logo.ErrSite, logo.ErrImage, logo.ErrNotFound:
				WriteProblem(w, http.StatusUnprocessableEntity, err.Error(), "")
			default:
				a.fail(w, err)
			}
			return
		}
		logoID, err := a.ledger.Entries.SetLogo(r.Context(), who, of, id, site, image)
		a.reply(w, http.StatusOK, struct {
			Logo uuid.UUID `json:"logo"`
			Site string    `json:"site,omitempty"`
		}{logoID, site}, err)
	}
}

func (a *api) deleteLogo(of entries.LogoOf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pathID(w, r, "id"); ok {
			a.reply(w, 0, nil, a.ledger.Entries.DeleteLogo(r.Context(), membership(r).who, of, id))
		}
	}
}

func (a *api) logo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "logo")
	if !ok {
		return
	}
	image, err := a.ledger.Entries.Logo(r.Context(), membership(r).who, id)
	if err != nil {
		a.fail(w, err)
		return
	}
	// A new image has a new id: this one never changes.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("Content-Type", "image/png")
	w.Write(image)
}
