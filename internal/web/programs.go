package web

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

type nameInput struct {
	Name string `json:"name"`
}

func (in nameInput) name() (string, error) {
	n := strings.TrimSpace(in.Name)
	if n == "" {
		return "", badRequest("name is required")
	}
	return n, nil
}

func (s *Server) listSingers(w http.ResponseWriter, r *http.Request) {
	singers, err := s.store.ListSingers(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeCached(w, r, singers)
}

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *Server) saveSinger(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	name := strings.TrimSpace(in.Name)
	// Singer names are used as "@Name" markers, which can't contain spaces.
	if name == "" || strings.ContainsAny(name, " \t+@") {
		s.writeErr(w, r, badRequest("name is required and may not contain spaces, + or @"))
		return
	}
	if !colorRe.MatchString(in.Color) {
		s.writeErr(w, r, badRequest("color must look like #rrggbb"))
		return
	}
	sg, err := s.store.SaveSinger(r.Context(), name, in.Color)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.changed(r.Context())
	writeJSON(w, http.StatusOK, sg)
}

func (s *Server) deleteSinger(w http.ResponseWriter, r *http.Request) {
	s.deleteByID(w, r, s.store.DeleteSinger)
}

func (s *Server) listPrograms(w http.ResponseWriter, r *http.Request) {
	programs, err := s.store.ListPrograms(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	d, err := s.store.GetDisplay(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeCached(w, r, map[string]any{"programs": programs, "activeId": d.ProgramID})
}

func (s *Server) createProgram(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Sets int    `json:"sets"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	name, err := nameInput{in.Name}.name()
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if in.Sets < 0 || in.Sets > 50 {
		s.writeErr(w, r, badRequest("sets must be between 0 and 50"))
		return
	}
	p, err := s.store.CreateProgram(r.Context(), name, in.Sets)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.log.Info("program created", "id", p.ID, "name", p.Name)
	s.changed(r.Context())
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) getProgram(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	p, err := s.store.GetProgram(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeCached(w, r, p)
}

func (s *Server) renameProgram(w http.ResponseWriter, r *http.Request) {
	s.renameByID(w, r, s.store.RenameProgram)
}

func (s *Server) deleteProgram(w http.ResponseWriter, r *http.Request) {
	s.deleteByID(w, r, s.store.DeleteProgram)
}

func (s *Server) addSet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in nameInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	name, err := in.name()
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	st, err := s.store.AddSet(r.Context(), id, name)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.changed(r.Context())
	writeJSON(w, http.StatusCreated, st)
}

func (s *Server) renameSet(w http.ResponseWriter, r *http.Request) {
	s.renameByID(w, r, s.store.RenameSet)
}

func (s *Server) deleteSet(w http.ResponseWriter, r *http.Request) {
	s.deleteByID(w, r, s.store.DeleteSet)
}

func (s *Server) moveSet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in struct {
		Index int `json:"index"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := s.store.MoveSet(r.Context(), id, in.Index); err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.changed(r.Context())
	ok(w)
}

func (s *Server) addItems(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in struct {
		SongIDs []int64 `json:"songIds"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if len(in.SongIDs) == 0 {
		s.writeErr(w, r, badRequest("songIds is required"))
		return
	}
	if err := s.store.AddItems(r.Context(), id, in.SongIDs); err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.changed(r.Context())
	ok(w)
}

func (s *Server) removeItem(w http.ResponseWriter, r *http.Request) {
	s.deleteByID(w, r, s.store.RemoveItem)
}

func (s *Server) moveItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in struct {
		SetID int64 `json:"setId"`
		Index int   `json:"index"`
	}
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := s.store.MoveItem(r.Context(), id, in.SetID, in.Index); err != nil {
		if strings.Contains(err.Error(), "another program") {
			err = badRequest(err.Error())
		}
		s.writeErr(w, r, err)
		return
	}
	s.changed(r.Context())
	ok(w)
}

func (s *Server) renameByID(w http.ResponseWriter, r *http.Request, rename func(ctx context.Context, id int64, name string) error) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in nameInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	name, err := in.name()
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := rename(r.Context(), id, name); err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.changed(r.Context())
	ok(w)
}

func (s *Server) deleteByID(w http.ResponseWriter, r *http.Request, del func(ctx context.Context, id int64) error) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := del(r.Context(), id); err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.changed(r.Context())
	ok(w)
}
