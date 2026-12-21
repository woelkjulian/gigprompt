package web

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"

	"teleprompter/internal/lyrics"
	"teleprompter/internal/navigator"
	"teleprompter/internal/store"
)

const (
	minFontScale = 0.5
	maxFontScale = 3
)

type displayView struct {
	ProgramID   int64  `json:"programId"`
	ProgramName string `json:"programName"`
	ItemID      int64  `json:"itemId"`
	// Page is navigator.LastPage until the box display has laid out a song
	// entered from behind.
	Page  int `json:"page"`
	Pages int `json:"pages"`
	// AnchorLine is the first line on the box display's current page, -1 for
	// "last page". Tablets with other font sizes show the page containing it.
	AnchorLine      int            `json:"anchorLine"`
	GlobalFontScale float64        `json:"globalFontScale"`
	FontScale       float64        `json:"fontScale"`
	Index           int            `json:"index"`
	Total           int            `json:"total"`
	SetName         string         `json:"setName"`
	SetPos          int            `json:"setPos"`
	SetSize         int            `json:"setSize"`
	Song            *songView      `json:"song"`
	Next            string         `json:"next"`
	Singers         []store.Singer `json:"singers"`
	// BoxConnected tells tablets whether the stage screen leads the page
	// layout or they have to.
	BoxConnected bool   `json:"boxConnected"`
	Theme        string `json:"theme"`
}

type songView struct {
	ID        int64         `json:"id"`
	Title     string        `json:"title"`
	Lines     []lyrics.Line `json:"lines"`
	ShowPDF   bool          `json:"showPdf"`
	PDFPages  int           `json:"pdfPages"`
	FontScale *float64      `json:"fontScale,omitempty"`
	UpdatedAt string        `json:"updatedAt"`
}

func newSongView(song store.Song) *songView {
	doc := lyrics.Parse(song.Body)
	if doc.Lines == nil {
		doc.Lines = []lyrics.Line{}
	}
	return &songView{
		ID: song.ID, Title: song.Title, Lines: doc.Lines,
		ShowPDF: song.ShowPDF && song.PDFPages > 0, PDFPages: song.PDFPages,
		FontScale: song.FontScale, UpdatedAt: song.UpdatedAt,
	}
}

// getSongView serves one song prepared for display, for tablets browsing on
// their own.
func (s *Server) getSongView(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	song, err := s.store.GetSong(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newSongView(song))
}

// reconcile makes the stored display position valid for the current data:
// it picks a program if none is active and moves off removed items. Callers
// hold s.mu.
func (s *Server) reconcile(ctx context.Context) (store.Display, store.Program, error) {
	d, err := s.store.GetDisplay(ctx)
	if err != nil {
		return d, store.Program{}, err
	}
	orig := d
	var p store.Program
	if d.ProgramID != 0 {
		p, err = s.store.GetProgram(ctx, d.ProgramID)
		if errors.Is(err, store.ErrNotFound) {
			d.ProgramID = 0
		} else if err != nil {
			return d, p, err
		}
	}
	if d.ProgramID == 0 {
		programs, err := s.store.ListPrograms(ctx)
		if err != nil {
			return d, p, err
		}
		if len(programs) > 0 {
			if p, err = s.store.GetProgram(ctx, programs[0].ID); err != nil {
				return d, p, err
			}
			d.ProgramID = p.ID
		}
	}
	pos, idx := navigator.Resolve(p.PlayOrder(), navigator.Pos{ItemID: d.ItemID, Page: d.Page}, d.LastIndex)
	d = moveTo(d, pos, idx)
	if d != orig {
		if err := s.store.SaveDisplay(ctx, d); err != nil {
			return d, p, err
		}
	}
	return d, p, nil
}

func moveTo(d store.Display, pos navigator.Pos, idx int) store.Display {
	if pos.ItemID != d.ItemID {
		d.Pages = 1 // unknown until the box display reports its layout
	}
	d.ItemID, d.Page = pos.ItemID, pos.Page
	if idx >= 0 {
		d.LastIndex = idx
	}
	return d
}

// Navigate applies a footswitch or remote action.
func (s *Server) Navigate(ctx context.Context, a navigator.Action) error {
	if !a.Valid() {
		return badRequest("unknown action " + string(a))
	}
	s.mu.Lock()
	d, p, err := s.reconcile(ctx)
	if err == nil {
		pos, idx := navigator.Apply(p.PlayOrder(), navigator.Pos{ItemID: d.ItemID, Page: d.Page}, d.LastIndex, d.Pages, a)
		d = moveTo(d, pos, idx)
		err = s.store.SaveDisplay(ctx, d)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.log.Info("navigate", "action", a, "item", d.ItemID, "page", d.Page)
	s.hub.Publish()
	return nil
}

func (s *Server) getDisplay(w http.ResponseWriter, r *http.Request) {
	v, err := s.view(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeCached(w, r, v)
}

func (s *Server) view(ctx context.Context) (displayView, error) {
	s.mu.Lock()
	d, p, err := s.reconcile(ctx)
	lay := s.layout
	s.mu.Unlock()
	if err != nil {
		return displayView{}, err
	}
	singers, err := s.store.ListSingers(ctx)
	if err != nil {
		return displayView{}, err
	}
	v := displayView{
		ProgramID: p.ID, ProgramName: p.Name, ItemID: d.ItemID, Page: d.Page, Pages: d.Pages,
		GlobalFontScale: d.FontScale, FontScale: d.FontScale, Index: -1, Singers: singers,
		BoxConnected: s.hub.Clients()["box"] > 0, Theme: d.Theme,
	}
	switch {
	case d.Page == navigator.LastPage:
		v.AnchorLine = -1
	case lay.itemID == d.ItemID && d.Page < len(lay.anchors):
		v.AnchorLine = lay.anchors[d.Page]
	}

	var songID int64
	order := p.PlayOrder()
	v.Total = len(order)
	for _, st := range p.Sets {
		for i, it := range st.Items {
			if it.ID == d.ItemID {
				songID, v.SetName, v.SetPos, v.SetSize = it.SongID, st.Name, i+1, len(st.Items)
			}
		}
	}
	if songID == 0 {
		return v, nil
	}
	v.Index = slices.Index(order, d.ItemID)
	if v.Index+1 < len(order) {
		for _, st := range p.Sets {
			for _, it := range st.Items {
				if it.ID == order[v.Index+1] {
					v.Next = it.Title
				}
			}
		}
	}
	song, err := s.store.GetSong(ctx, songID)
	if err != nil {
		return displayView{}, err
	}
	if song.FontScale != nil {
		v.FontScale = round2(d.FontScale * *song.FontScale)
	}
	v.Song = newSongView(song)
	return v, nil
}

func (s *Server) displayAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action navigator.Action `json:"action"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := s.Navigate(r.Context(), in.Action); err != nil {
		s.writeErr(w, r, err)
		return
	}
	ok(w)
}

func (s *Server) displayGoto(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ItemID int64 `json:"itemId"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.mu.Lock()
	d, p, err := s.reconcile(r.Context())
	if err == nil {
		idx := slices.Index(p.PlayOrder(), in.ItemID)
		if idx < 0 {
			err = store.ErrNotFound
		} else {
			d = moveTo(d, navigator.Pos{ItemID: in.ItemID}, idx)
			d.Page, d.Pages = 0, 1 // also restart when tapping the current song
			err = s.store.SaveDisplay(r.Context(), d)
		}
	}
	s.mu.Unlock()
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.log.Info("goto", "item", in.ItemID)
	s.hub.Publish()
	ok(w)
}

func (s *Server) activateProgram(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.mu.Lock()
	_, err = s.store.GetProgram(r.Context(), id)
	if err == nil {
		var d store.Display
		if d, err = s.store.GetDisplay(r.Context()); err == nil {
			d.ProgramID, d.ItemID, d.Page, d.LastIndex, d.Pages = id, 0, 0, 0, 1
			if err = s.store.SaveDisplay(r.Context(), d); err == nil {
				_, _, err = s.reconcile(r.Context())
			}
		}
	}
	s.mu.Unlock()
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.log.Info("program activated", "id", id)
	s.hub.Publish()
	ok(w)
}

// displayFont changes the global font scale by delta, or sets it to scale.
func (s *Server) displayFont(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Delta float64 `json:"delta"`
		Scale float64 `json:"scale"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	scale, err := s.setFont(r.Context(), func(cur float64) float64 {
		if in.Scale != 0 {
			return in.Scale
		}
		return cur + in.Delta
	})
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]float64{"fontScale": scale})
}

// displayTheme switches the stage screen and tablets between dark and light.
func (s *Server) displayTheme(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Theme string `json:"theme"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if in.Theme != "dark" && in.Theme != "light" {
		s.writeErr(w, r, badRequest(`theme must be "dark" or "light"`))
		return
	}
	s.mu.Lock()
	d, err := s.store.GetDisplay(r.Context())
	if err == nil {
		d.Theme = in.Theme
		err = s.store.SaveDisplay(r.Context(), d)
	}
	s.mu.Unlock()
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.log.Info("display theme", "theme", in.Theme)
	s.hub.Publish()
	ok(w)
}

// AdjustFont changes the global font scale by delta, for footswitch pedals.
func (s *Server) AdjustFont(ctx context.Context, delta float64) error {
	_, err := s.setFont(ctx, func(cur float64) float64 { return cur + delta })
	return err
}

func (s *Server) setFont(ctx context.Context, target func(float64) float64) (float64, error) {
	s.mu.Lock()
	d, err := s.store.GetDisplay(ctx)
	if err == nil {
		d.FontScale = round2(min(max(target(d.FontScale), minFontScale), maxFontScale))
		err = s.store.SaveDisplay(ctx, d)
	}
	s.mu.Unlock()
	if err != nil {
		return 0, err
	}
	s.hub.Publish()
	return d.FontScale, nil
}

// displayLayout is reported by the box display after laying out the current
// song: how many pages it has, which page it shows (resolving LastPage, or
// keeping the anchor line after a font change) and where each page starts.
// Without a box display connected, a tablet's report counts instead, so
// paging keeps working from phones when the stage screen is down.
func (s *Server) displayLayout(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ItemID  int64  `json:"itemId"`
		Pages   int    `json:"pages"`
		Page    int    `json:"page"`
		Anchors []int  `json:"anchors"`
		Role    string `json:"role"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if in.Role != "box" && s.hub.Clients()["box"] > 0 {
		ok(w)
		return
	}
	s.mu.Lock()
	d, err := s.store.GetDisplay(r.Context())
	changed := false
	// A report for an item we already moved away from is stale.
	if err == nil && in.ItemID == d.ItemID && d.ItemID != 0 {
		orig := d
		d.Pages = max(in.Pages, 1)
		d.Page = min(max(in.Page, 0), d.Pages-1)
		changed = d != orig || s.layout.itemID != in.ItemID || !slices.Equal(s.layout.anchors, in.Anchors)
		s.layout = layout{itemID: in.ItemID, anchors: in.Anchors}
		if d != orig {
			err = s.store.SaveDisplay(r.Context(), d)
		}
	}
	s.mu.Unlock()
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if changed {
		s.hub.Publish()
	}
	ok(w)
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
