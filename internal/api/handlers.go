package api

import (
	"net/http"

	"github.com/ckr0n/garage-log/internal/store"
)

func (s *Server) listVehicles(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListVehicles(r.Context())
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"vehicles": list, "count": len(list)})
}

func (s *Server) createVehicle(w http.ResponseWriter, r *http.Request) {
	var in store.VehicleInput
	if !s.decode(w, r, &in) {
		return
	}
	v, err := s.st.CreateVehicle(r.Context(), in)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, v)
}

func (s *Server) getVehicle(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	v, err := s.st.GetVehicle(r.Context(), id)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, v)
}

func (s *Server) replaceVehicle(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in store.VehicleInput
	if !s.decode(w, r, &in) {
		return
	}
	v, err := s.st.ReplaceVehicle(r.Context(), id, in)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, v)
}

func (s *Server) listVisits(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	f := store.VisitFilter{
		From: r.URL.Query().Get("from"),
		To:   r.URL.Query().Get("to"),
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := parsePositive(raw); err == nil {
			f.Limit = n
		}
	}
	list, err := s.st.ListVisits(r.Context(), id, f)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"visits": list, "count": len(list)})
}

func (s *Server) createVisit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in store.VisitInput
	if !s.decode(w, r, &in) {
		return
	}
	v, err := s.st.CreateVisit(r.Context(), id, in)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, v)
}

func (s *Server) getVisit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	v, err := s.st.GetVisit(r.Context(), id)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, v)
}

func (s *Server) deleteVisit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.st.DeleteVisit(r.Context(), id); err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"deleted": id})
}

func (s *Server) patchVisit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var p store.VisitPatch
	if !s.decode(w, r, &p) {
		return
	}
	v, err := s.st.PatchVisit(r.Context(), id, p)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, v)
}

func (s *Server) addWork(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in store.WorkInput
	if !s.decode(w, r, &in) {
		return
	}
	res, err := s.st.AddWork(r.Context(), id, in)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, res)
}

func (s *Server) patchWork(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var p store.WorkPatch
	if !s.decode(w, r, &p) {
		return
	}
	res, err := s.st.PatchWork(r.Context(), id, p)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, res)
}

func (s *Server) deleteWork(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	res, err := s.st.DeleteWork(r.Context(), id)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, res)
}

func (s *Server) addPart(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in store.PartLineInput
	if !s.decode(w, r, &in) {
		return
	}
	res, err := s.st.AddPart(r.Context(), id, in)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, res)
}

func (s *Server) patchPart(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var p store.PartPatch
	if !s.decode(w, r, &p) {
		return
	}
	res, err := s.st.PatchPart(r.Context(), id, p)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, res)
}

func (s *Server) deletePart(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	res, err := s.st.DeletePart(r.Context(), id)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, res)
}

func (s *Server) reorderVisit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in store.OrderInput
	if !s.decode(w, r, &in) {
		return
	}
	res, err := s.st.ReorderVisit(r.Context(), id, in)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, res)
}

func (s *Server) patchRule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var p store.RulePatch
	if !s.decode(w, r, &p) {
		return
	}
	rule, err := s.st.PatchRule(r.Context(), id, p)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, rule)
}

func (s *Server) deleteOdometer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.st.DeleteOdometerReading(r.Context(), id); err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"deleted": id})
}

func (s *Server) deleteFluid(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.st.DeleteFluidReading(r.Context(), id); err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"deleted": id})
}

func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	sum, err := s.st.Summary(r.Context(), id)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, sum)
}

func (s *Server) due(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	list, err := s.st.DueList(r.Context(), id)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"due": list, "count": len(list)})
}

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	d, err := s.st.DueList(r.Context(), id)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"rules": d, "count": len(d)})
}

func (s *Server) createRule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in store.RuleInput
	if !s.decode(w, r, &in) {
		return
	}
	rule, err := s.st.CreateRule(r.Context(), id, in)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, rule)
}

func (s *Server) listDeferred(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	list, err := s.st.ListDeferred(r.Context(), id, r.URL.Query().Get("status"))
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"deferred": list, "count": len(list)})
}

func (s *Server) createDeferred(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in store.DeferredInput
	if !s.decode(w, r, &in) {
		return
	}
	d, err := s.st.CreateDeferred(r.Context(), id, in)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, d)
}

func (s *Server) patchDeferred(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var p store.DeferredPatch
	if !s.decode(w, r, &p) {
		return
	}
	d, err := s.st.PatchDeferred(r.Context(), id, p)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, d)
}

func (s *Server) partLife(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	list, err := s.st.PartLifeList(r.Context(), id)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"parts": list, "count": len(list)})
}

func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	body, err := s.st.ExportCSV(r.Context(), id)
	if err != nil {
		s.err(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=garage-log.csv")
	_, _ = w.Write(body)
}

func (s *Server) addOdometer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		ReadOn string `json:"read_on"`
		Km     int64  `json:"km"`
		Note   string `json:"note"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	res, err := s.st.AddOdometer(r.Context(), id, in.ReadOn, in.Km, "manual", in.Note)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, res)
}

func (s *Server) listFluids(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	rep, err := s.st.FluidReport(r.Context(), id, r.URL.Query().Get("fluid"))
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, rep)
}

func (s *Server) addFluid(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in store.FluidInput
	if !s.decode(w, r, &in) {
		return
	}
	reading, err := s.st.AddFluidReading(r.Context(), id, in)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, reading)
}

func (s *Server) listShops(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListShops(r.Context())
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"shops": list, "count": len(list)})
}

func (s *Server) createShop(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Address string `json:"address"`
		Phone   string `json:"phone"`
		INN     string `json:"inn"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	sh, err := s.st.CreateShop(r.Context(), in.Name, in.Kind, in.Address, in.Phone, in.INN)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, sh)
}

func (s *Server) addAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.createAttachment(w, r, "vehicle", id)
}

func (s *Server) addVisitAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.createAttachment(w, r, "visit", id)
}

func (s *Server) createAttachment(w http.ResponseWriter, r *http.Request, entity string, entityID int64) {
	var in struct {
		Path string `json:"path"`
		Mime string `json:"mime"`
		Note string `json:"note"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	a, err := s.st.AddAttachment(r.Context(), entity, entityID, in.Path, in.Mime, in.Note)
	if err != nil {
		s.err(w, err)
		return
	}
	s.created(w, a)
}

func (s *Server) listVehicleAttachments(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.listAttachments(w, r, "vehicle", id)
}

func (s *Server) listVisitAttachments(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.listAttachments(w, r, "visit", id)
}

func (s *Server) listAttachments(w http.ResponseWriter, r *http.Request, entity string, entityID int64) {
	list, err := s.st.ListAttachments(r.Context(), entity, entityID)
	if err != nil {
		s.err(w, err)
		return
	}
	s.ok(w, map[string]any{"attachments": list, "count": len(list)})
}
