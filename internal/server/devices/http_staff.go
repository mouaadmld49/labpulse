package devices

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/server/platform"
)

// Guard protects the routes used by people. Built from the auth module.
type Guard struct {
	View, Maintain, Manage func(http.Handler) http.Handler
	Viewer                 func(context.Context) Viewer
	// StillAllowed checks again the session of a long connection.
	StillAllowed func(*http.Request) bool
}

// StaffHTTP exposes the module to people.
type StaffHTTP struct {
	svc     *Service
	guard   Guard
	address Address
}

// NewStaffHTTP builds the handlers.
func NewStaffHTTP(svc *Service, guard Guard, address Address) *StaffHTTP {
	return &StaffHTTP{svc, guard, address}
}

// Routes registers the routes under /api/v1.
func (h *StaffHTTP) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.guard.View)
		r.Get("/rooms", h.rooms)
		r.Get("/devices/{id}", h.device)
		r.Get("/stream", h.stream)
	})
	r.With(h.guard.Maintain).Put("/devices/{id}/maintenance", h.maintenance)
	r.Group(func(r chi.Router) {
		r.Use(h.guard.Manage)
		r.Post("/rooms", h.createRoom)
		r.Put("/rooms/{id}", h.changeRoom)
		r.Delete("/rooms/{id}", h.deleteRoom)
		r.Get("/devices/unplaced", h.unplaced)
		r.Put("/devices/{id}/place", h.place)
		r.Get("/rooms/{id}/qr-codes", h.qrCodes)
		r.Get("/rooms/{id}/hours", h.hours)
		r.Put("/rooms/{id}/hours", h.setHours)
		r.Put("/devices/{id}/purchase-year", h.setPurchaseYear)
		r.Post("/devices/{id}/accept-hardware", h.acceptHardware)
		r.Post("/devices/{id}/retire", h.retire)
		r.Post("/devices/{id}/forget-duplicate", h.forgetDuplicate)
		r.Post("/enrollment-keys", h.enrollmentKey)
		r.Get("/users/{id}/rooms", h.userRooms)
		r.Put("/users/{id}/rooms", h.setUserRooms)
	})
}

type seatJSON struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type deviceJSON struct {
	ID          uuid.UUID  `json:"id"`
	Code        *string    `json:"code"`
	ShortCode   string     `json:"shortCode"`
	OS          string     `json:"os"`
	State       State      `json:"state"`
	Seat        *seatJSON  `json:"seat"`
	LastSeenAt  *time.Time `json:"lastSeenAt"`
	CPU         *int       `json:"cpu"`
	RAM         *int       `json:"ram"`
	Temperature *int       `json:"temperature"`
	Duplicate   bool       `json:"duplicate"`
}

func toDeviceJSON(d Device) deviceJSON {
	out := deviceJSON{
		ID: d.ID, ShortCode: d.ShortCode, OS: d.OS, State: d.State, Seat: (*seatJSON)(d.Seat),
		LastSeenAt: d.LastSeenAt, Duplicate: d.DuplicateSince != nil,
	}
	if d.Code != "" {
		out.Code = &d.Code
	}
	// The last reading of a silent computer is not its present state.
	if c := d.State; c == StateOnline || c == StateAlert || (c == StateMaintenance && d.GoodbyeReason == "") {
		out.CPU, out.RAM, out.Temperature = rounded(d.CPU), rounded(d.RAM), rounded(d.Temperature)
	}
	return out
}

func rounded(v *float32) *int {
	if v == nil {
		return nil
	}
	n := int(math.Round(float64(*v)))
	return &n
}

func toDevicesJSON(list []Device) []deviceJSON {
	out := make([]deviceJSON, len(list))
	for i, d := range list {
		out[i] = toDeviceJSON(d)
	}
	return out
}

type roomJSON struct {
	ID      uuid.UUID    `json:"id"`
	Code    string       `json:"code"`
	Name    string       `json:"name"`
	Columns int          `json:"columns"`
	Rows    int          `json:"rows"`
	Devices []deviceJSON `json:"devices"`
}

func (h *StaffHTTP) rooms(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Overview(r.Context(), h.guard.Viewer(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]roomJSON, len(list))
	for i, m := range list {
		out[i] = roomJSON{m.ID, m.Code, m.Name, m.Columns, m.Rows, toDevicesJSON(m.Devices)}
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *StaffHTTP) device(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, inventory, err := h.svc.Device(r.Context(), h.guard.Viewer(r.Context()), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	type part struct {
		Kind  string `json:"kind"`
		Model string `json:"model"`
		Bytes *int64 `json:"bytes"`
	}
	out := struct {
		deviceJSON
		AgentVersion       *string    `json:"agentVersion"`
		EnrolledAt         time.Time  `json:"enrolledAt"`
		ClockOffsetSeconds int        `json:"clockOffsetSeconds"`
		Components         []part     `json:"components"`
		InventoryAt        *time.Time `json:"inventoryAt"`
		PurchaseYear       *int       `json:"purchaseYear"`
	}{
		deviceJSON: toDeviceJSON(d), EnrolledAt: d.EnrolledAt, ClockOffsetSeconds: int(d.ClockOffset.Seconds()),
		Components: []part{}, InventoryAt: inventory.ReceivedAt, PurchaseYear: d.PurchaseYear,
	}
	if d.AgentVersion != "" {
		out.AgentVersion = &d.AgentVersion
	}
	for _, c := range inventory.Components {
		p := part{Kind: c.Kind, Model: c.Model}
		if c.Bytes > 0 {
			p.Bytes = &c.Bytes
		}
		out.Components = append(out.Components, p)
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

func (h *StaffHTTP) unplaced(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Unplaced(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": toDevicesJSON(list)})
}

func (h *StaffHTTP) createRoom(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code    string `json:"code"`
		Name    string `json:"name"`
		Columns int    `json:"columns"`
		Rows    int    `json:"rows"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	actor := h.guard.Viewer(r.Context()).ID
	room, err := h.svc.AddRoom(r.Context(), &actor, Room{Code: in.Code, Name: in.Name, Columns: in.Columns, Rows: in.Rows})
	if err != nil {
		writeError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, map[string]any{"id": room.ID, "code": room.Code})
}

func (h *StaffHTTP) changeRoom(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name    string `json:"name"`
		Columns int    `json:"columns"`
		Rows    int    `json:"rows"`
		Seats   []struct {
			DeviceID uuid.UUID `json:"deviceId"`
			X        int       `json:"x"`
			Y        int       `json:"y"`
		} `json:"seats"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	seats := make([]Placement, len(in.Seats))
	for i, s := range in.Seats {
		seats[i] = Placement{s.DeviceID, &Seat{s.X, s.Y}}
	}
	h.done(w, r, h.svc.ChangeRoom(r.Context(), h.guard.Viewer(r.Context()).ID,
		Room{ID: id, Name: in.Name, Columns: in.Columns, Rows: in.Rows}, seats))
}

func (h *StaffHTTP) deleteRoom(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		h.done(w, r, h.svc.DeleteRoom(r.Context(), h.guard.Viewer(r.Context()).ID, id))
	}
}

func (h *StaffHTTP) place(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Code    string `json:"code"`
		Replace bool   `json:"replace"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	h.done(w, r, h.svc.PlaceDevice(r.Context(), h.guard.Viewer(r.Context()).ID, id, in.Code, in.Replace))
}

func (h *StaffHTTP) retire(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		h.done(w, r, h.svc.RetireDevice(r.Context(), h.guard.Viewer(r.Context()).ID, id))
	}
}

func (h *StaffHTTP) acceptHardware(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		h.done(w, r, h.svc.AcceptHardware(r.Context(), h.guard.Viewer(r.Context()).ID, id))
	}
}

func (h *StaffHTTP) setPurchaseYear(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Year *int `json:"year"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	h.done(w, r, h.svc.SetPurchaseYear(r.Context(), h.guard.Viewer(r.Context()).ID, id, in.Year))
}

func (h *StaffHTTP) qrCodes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	list, err := h.svc.QRCodes(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	type codeJSON struct {
		Label string `json:"label"`
		URL   string `json:"url"`
	}
	out := make([]codeJSON, len(list))
	for i, c := range list {
		out[i] = codeJSON{c.Label, h.address.QRURL + "/r/" + c.Code}
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

type hoursJSON struct {
	Days []*DayHours `json:"days"`
}

func (h *StaffHTTP) hours(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	hours, err := h.svc.OpeningHours(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, hoursJSON{hours[:]})
}

func (h *StaffHTTP) setHours(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in hoursJSON
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	if len(in.Days) != 7 {
		writeError(w, r, ErrInvalidHours)
		return
	}
	h.done(w, r, h.svc.SetOpeningHours(r.Context(), h.guard.Viewer(r.Context()).ID, id, OpeningHours(in.Days)))
}

func (h *StaffHTTP) forgetDuplicate(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		h.done(w, r, h.svc.ForgetDuplicate(r.Context(), h.guard.Viewer(r.Context()).ID, id))
	}
}

func (h *StaffHTTP) maintenance(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	viewer := h.guard.Viewer(r.Context())
	err := h.svc.Sees(r.Context(), viewer, id)
	if err == nil {
		err = h.svc.SetMaintenance(r.Context(), viewer.ID, id, in.On)
	}
	h.done(w, r, err)
}

func (h *StaffHTTP) enrollmentKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Uses int `json:"uses"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	actor := h.guard.Viewer(r.Context()).ID
	key, err := h.svc.EnrollmentKey(r.Context(), &actor, h.address, in.Uses)
	if err != nil {
		writeError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, map[string]string{"key": key, "server": h.address.PublicURL})
}

func (h *StaffHTTP) userRooms(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rooms, err := h.svc.UserRooms(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"roomIds": append([]uuid.UUID{}, rooms...)})
}

func (h *StaffHTTP) setUserRooms(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		RoomIDs []uuid.UUID `json:"roomIds"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	h.done(w, r, h.svc.SetUserRooms(r.Context(), h.guard.Viewer(r.Context()).ID, id, in.RoomIDs))
}

const (
	pingPeriod    = 15 * time.Second
	recheckPeriod = time.Minute
)

// stream sends changes as Server-Sent Events: "devices" with a list of computers,
// "structure" when everything must be read again, "alerts", "tickets"
// or "exams" for these only, and "ping" so that the browser
// can tell a quiet room from a broken connection.
func (h *StaffHTTP) stream(w http.ResponseWriter, r *http.Request) {
	viewer := h.guard.Viewer(r.Context())
	sees, err := h.svc.visible(r.Context(), viewer)
	if err != nil {
		writeError(w, r, err)
		return
	}
	updates, cancel := h.svc.Subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	out := http.NewResponseController(w)
	send := func(event string, data any) bool {
		body, err := json.Marshal(data)
		if err != nil {
			return false
		}
		// The limit of ordinary answers does not suit a connection that stays open.
		_ = out.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, body); err != nil {
			return false
		}
		return out.Flush() == nil
	}
	if !send("ping", nil) {
		return
	}
	ping, recheck := time.NewTicker(pingPeriod), time.NewTicker(recheckPeriod)
	defer ping.Stop()
	defer recheck.Stop()
	for {
		ok := true
		select {
		case <-r.Context().Done():
			return
		case u, open := <-updates:
			if !open {
				return // the browser connects again and reads everything
			}
			changed := []deviceJSON{}
			for _, d := range u.Devices {
				if d.Room != nil && sees(d.Room) {
					changed = append(changed, toDeviceJSON(d))
				}
			}
			if len(changed) > 0 {
				ok = send("devices", changed)
			}
			if ok && u.Structure {
				ok = send("structure", nil)
			}
			if ok && u.Alerts {
				ok = send("alerts", nil)
			}
			if ok && u.Tickets {
				ok = send("tickets", nil)
			}
			if ok && u.Exams {
				ok = send("exams", nil)
			}
		case <-ping.C:
			ok = send("ping", nil)
		case <-recheck.C:
			if !h.guard.StillAllowed(r) {
				return
			}
			if sees, err = h.svc.visible(r.Context(), viewer); err != nil {
				return
			}
		}
		if !ok {
			return
		}
	}
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		platform.WriteProblem(w, http.StatusNotFound, "not_found", "")
	}
	return id, err == nil
}

func (h *StaffHTTP) done(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
