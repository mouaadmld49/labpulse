package alerts

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"

	"labpulse/internal/protocol"
	"labpulse/internal/server/devices"
	"labpulse/internal/server/ingest"
)

// Fleet is what the engine reads from the devices module.
type Fleet interface {
	Fleet(ctx context.Context) ([]devices.Computer, error)
	HardwareChanges(ctx context.Context) (map[uuid.UUID]devices.HardwareChange, error)
	VisibleRooms(ctx context.Context, v devices.Viewer) ([]uuid.UUID, bool, error)
}

// Measures is what the engine reads from the ingest module.
type Measures interface {
	Recent(ctx context.Context, since time.Time) (map[uuid.UUID][]ingest.Reading, error)
	TemperatureHours(ctx context.Context, device uuid.UUID, since time.Time) ([]ingest.Reading, error)
	VolumeDays(ctx context.Context, since time.Time) (map[uuid.UUID][]ingest.VolumeDay, error)
	FailingDisks(ctx context.Context) (map[uuid.UUID]string, error)
}

type openIncident struct {
	Incident
	members []uuid.UUID
}

// situation is what is open before an evaluation.
type situation struct {
	computers []devices.Computer
	settings  map[uuid.UUID]Settings
	open      map[uuid.UUID]map[Rule]Alert
}

func (s *Service) situation(ctx context.Context) (situation, error) {
	computers, err := s.fleet.Fleet(ctx)
	if err != nil {
		return situation{}, err
	}
	settings, err := s.repo.settings(ctx)
	if err != nil {
		return situation{}, err
	}
	alerts, err := s.repo.open(ctx)
	if err != nil {
		return situation{}, err
	}
	out := situation{computers, settings, map[uuid.UUID]map[Rule]Alert{}}
	for _, a := range alerts {
		if out.open[a.Device] == nil {
			out.open[a.Device] = map[Rule]Alert{}
		}
		out.open[a.Device][a.Rule] = a
	}
	return out, nil
}

func (s situation) setting(room *uuid.UUID, rule Rule) Setting {
	if room != nil {
		if custom, ok := s.settings[*room]; ok {
			return custom[rule]
		}
	}
	return standard[rule]
}

// apply carries out a decision. A rule that was switched off closes its alert. A
// computer without a room, or being repaired, gets no new alert.
func (s *Service) apply(ctx context.Context, now situation, c devices.Computer, rule Rule, d decision, details Details) error {
	alert, isOpen := now.open[c.ID][rule]
	if !now.setting(c.Room, rule).Enabled {
		d = closeIt
	}
	switch {
	case d == open && !isOpen && c.Room != nil && !c.Maintenance:
		return s.openAlert(ctx, c, rule, details)
	case d == closeIt && isOpen:
		return s.resolve(ctx, alert)
	default:
		return nil
	}
}

func (s *Service) openAlert(ctx context.Context, c devices.Computer, rule Rule, details Details) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	a := Alert{
		ID: id, Device: c.ID, Rule: rule, Severity: rule.severity(), Details: details,
		Label: c.Label, Room: c.Room, OpenedAt: s.clock.Now(),
	}
	return s.db.InTx(ctx, func(ctx context.Context) error {
		created, err := s.repo.insert(ctx, a)
		if err != nil || !created {
			return err
		}
		return s.outbox.Publish(ctx, EventOpened, event{Alert: &a.ID, Rule: rule, Device: &c.ID, Room: c.Room})
	})
}

func (s *Service) resolve(ctx context.Context, a Alert) error {
	return s.db.InTx(ctx, func(ctx context.Context) error {
		done, err := s.repo.resolve(ctx, a.ID, s.clock.Now())
		if err != nil || !done {
			return err
		}
		return s.outbox.Publish(ctx, EventResolved, event{Alert: &a.ID, Rule: a.Rule, Device: &a.Device, Room: a.Room})
	})
}

// EvaluateMeasures applies 7.3, 7.4 and 7.6, and the SMART rule. Every minute.
func (s *Service) EvaluateMeasures(ctx context.Context) error {
	now := s.clock.Now()
	current, err := s.situation(ctx)
	if err != nil {
		return err
	}
	longest := 0
	for _, d := range defaults {
		for _, c := range current.computers {
			if m := current.setting(c.Room, d.Rule).Minutes; m != nil {
				longest = max(longest, *m)
			}
		}
	}
	recent, err := s.measures.Recent(ctx, now.Add(-time.Duration(longest)*time.Minute-2*freshness))
	if err != nil {
		return err
	}
	// Yesterday too: a computer that has just started has no value today.
	volumes, err := s.measures.VolumeDays(ctx, now.AddDate(0, 0, -1))
	if err != nil {
		return err
	}
	failing, err := s.measures.FailingDisks(ctx)
	if err != nil {
		return err
	}
	changes, err := s.fleet.HardwareChanges(ctx)
	if err != nil {
		return err
	}
	inUse := map[uuid.UUID]bool{}
	for _, c := range current.computers {
		inUse[c.ID] = true
		if err := s.evaluateOne(ctx, current, c, now, recent[c.ID], volumes[c.ID], failing[c.ID], changes[c.ID]); err != nil {
			return fmt.Errorf("%s: %w", c.Label, err)
		}
	}
	// A retired computer needs no attention any more.
	for id, alerts := range current.open {
		if inUse[id] {
			continue
		}
		for _, a := range alerts {
			if err := s.resolve(ctx, a); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) evaluateOne(ctx context.Context, current situation, c devices.Computer, now time.Time,
	readings []ingest.Reading, volumes []ingest.VolumeDay, failingDisk string, change devices.HardwareChange,
) error {
	ram, temperature := split(readings)
	isOpen := func(r Rule) bool { _, ok := current.open[c.ID][r]; return ok }

	// 7.3, on what is sampled every minute.
	hot := false
	for _, m := range []struct {
		rule    Rule
		samples []sample
	}{{RAMHigh, ram}, {TempHigh, temperature}} {
		set := current.setting(c.Room, m.rule)
		d := threshold(isOpen(m.rule), m.samples, now, *set.OpenAt, *set.CloseAt, time.Duration(*set.Minutes)*time.Minute)
		if err := s.apply(ctx, current, c, m.rule, d, value(m.samples)); err != nil {
			return err
		}
		hot = hot || m.rule == TempHigh && set.Enabled && (d == open || isOpen(TempHigh) && d != closeIt)
	}

	if err := s.evaluateHabit(ctx, current, c, now, temperature, hot); err != nil {
		return err
	}

	// 7.3, on disks: one alert per computer, for the fullest volume.
	if full, ok := fullest(volumes); ok {
		set := current.setting(c.Room, DiskFull)
		d := keep
		if v := full.Percent; !isOpen(DiskFull) && v >= *set.OpenAt {
			d = open
		} else if isOpen(DiskFull) && v < *set.CloseAt {
			d = closeIt
		}
		if err := s.apply(ctx, current, c, DiskFull, d, Details{Value: number(round(full.Percent)), Volume: full.Volume}); err != nil {
			return err
		}
	}

	smart := closeIt
	if failingDisk != "" {
		smart = open
	}
	if err := s.apply(ctx, current, c, SmartFailing, smart, Details{Disk: failingDisk}); err != nil {
		return err
	}

	return s.evaluateHardware(ctx, current, c, change)
}

// evaluateHabit is 7.4. The history is read only for a computer that is hot now.
func (s *Service) evaluateHabit(ctx context.Context, current situation, c devices.Computer, now time.Time, samples []sample, hot bool) error {
	_, isOpen := current.open[c.ID][TempAbnormal]
	set := current.setting(c.Room, TempAbnormal)
	latest, fresh := latestFresh(samples, now)
	// The alert about the absolute limit already says it: one cause, one alert.
	if !isOpen && (hot || !fresh || latest <= *set.OpenAt) {
		return nil
	}
	if isOpen && !fresh {
		return s.apply(ctx, current, c, TempAbnormal, keep, Details{})
	}
	history, err := s.measures.TemperatureHours(ctx, c.ID, now.AddDate(0, 0, -30))
	if err != nil {
		return err
	}
	_, hours := split(history)
	usual, ok := learn(hours, now)
	if !ok {
		return nil
	}
	d := abnormal(isOpen, samples, now, usual, *set.OpenAt, *set.CloseAt, time.Duration(*set.Minutes)*time.Minute)
	return s.apply(ctx, current, c, TempAbnormal, d, Details{Value: number(round(latest)), Usual: number(round(usual.median))})
}

func (s *Service) evaluateHardware(ctx context.Context, current situation, c devices.Computer, change devices.HardwareChange) error {
	parts := func(list []protocol.Component) []Part {
		var out []Part
		for _, p := range list {
			out = append(out, Part{p.Kind, p.Model})
		}
		return out
	}
	details := Details{Removed: parts(change.Removed), Added: parts(change.Added)}
	d := keep
	switch {
	case len(details.Removed)+len(details.Added) == 0:
		d = closeIt // same as the reference, or accepted by an administrator
	case change.Confirmed:
		d = open
	}
	alert, isOpen := current.open[c.ID][HardwareChanged]
	same := slices.Equal(alert.Details.Removed, details.Removed) && slices.Equal(alert.Details.Added, details.Added)
	if d == open && isOpen && !same {
		return s.repo.setDetails(ctx, alert.ID, details)
	}
	return s.apply(ctx, current, c, HardwareChanged, d, details)
}

// EvaluateForecasts applies 7.5. Every hour: it looks at whole days.
func (s *Service) EvaluateForecasts(ctx context.Context) error {
	now := s.clock.Now()
	current, err := s.situation(ctx)
	if err != nil {
		return err
	}
	volumes, err := s.measures.VolumeDays(ctx, now.Add(-forecastWindow))
	if err != nil {
		return err
	}
	for _, c := range current.computers {
		byVolume := map[string][]dayValue{}
		for _, v := range volumes[c.ID] {
			byVolume[v.Volume] = append(byVolume[v.Volume], dayValue{v.Day, v.Percent})
		}
		soonest, name := math.Inf(1), ""
		for volume, days := range byVolume {
			if left, ok := daysUntilFull(days, now); ok && (left < soonest || left == soonest && volume < name) {
				soonest, name = left, volume
			}
		}
		set := current.setting(c.Room, DiskForecast)
		_, isOpen := current.open[c.ID][DiskForecast]
		d := forecast(isOpen, soonest, *set.OpenAt, *set.CloseAt)
		if _, full := current.open[c.ID][DiskFull]; full {
			d = closeIt // it is not a forecast any more
		}
		details := Details{Volume: name}
		if !math.IsInf(soonest, 1) {
			left := int(math.Ceil(soonest))
			details.Days = &left
		}
		if err := s.apply(ctx, current, c, DiskForecast, d, details); err != nil {
			return fmt.Errorf("%s: %w", c.Label, err)
		}
	}
	return nil
}

// EvaluatePresence applies 7.2 and 7.7: missing computers, alone or together.
func (s *Service) EvaluatePresence(ctx context.Context) error {
	current, err := s.situation(ctx)
	if err != nil {
		return err
	}
	incidents, err := s.repo.openIncidents(ctx)
	if err != nil {
		return err
	}
	byRoom, missing := map[uuid.UUID][]devices.Computer{}, map[uuid.UUID]bool{}
	for _, c := range current.computers {
		missing[c.ID] = c.Missing
		if c.Room != nil {
			byRoom[*c.Room] = append(byRoom[*c.Room], c)
		}
		if !c.Missing { // back, or switched off properly
			if err := s.apply(ctx, current, c, Unreachable, closeIt, Details{}); err != nil {
				return err
			}
		}
	}
	during := map[uuid.UUID]*openIncident{}
	for i := range incidents {
		n := &incidents[i]
		over, err := s.followIncident(ctx, n, missing)
		if err != nil {
			return err
		}
		if !over {
			during[n.Room] = n
		}
	}
	for room, computers := range byRoom {
		if err := s.evaluateRoom(ctx, current, room, computers, during[room]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) followIncident(ctx context.Context, n *openIncident, missing map[uuid.UUID]bool) (over bool, err error) {
	now, still := s.clock.Now(), 0
	for _, id := range n.members {
		if missing[id] {
			still++
		}
	}
	over, recovering := outageOver(still, len(n.members), n.recoveringAt, now)
	switch {
	case over:
		return true, s.resolveIncident(ctx, n.Incident)
	case recovering && n.recoveringAt == nil:
		return false, s.repo.setRecovering(ctx, n.ID, &now)
	case !recovering && n.recoveringAt != nil:
		return false, s.repo.setRecovering(ctx, n.ID, nil)
	}
	return false, nil
}

func (s *Service) evaluateRoom(ctx context.Context, current situation, room uuid.UUID, computers []devices.Computer, n *openIncident) error {
	var waiting []devices.Computer
	var lost []time.Time
	online := 0
	for _, c := range computers {
		if c.Online && !c.Maintenance {
			online++
		}
		_, alerted := current.open[c.ID][Unreachable]
		if !c.Missing || !c.Unexpected || c.Maintenance || alerted {
			continue
		}
		if n != nil {
			if slices.Contains(n.members, c.ID) {
				continue
			}
			if !c.LostAt.Before(n.OpenedAt.Add(-groupWindow)) {
				if err := s.joinIncident(ctx, n.Incident, c.ID); err != nil {
					return err
				}
				continue
			}
		}
		waiting = append(waiting, c)
		lost = append(lost, c.LostAt)
	}
	together := map[int]bool{}
	if n == nil {
		if group := roomOutage(lost, online); group != nil {
			members := make([]uuid.UUID, len(group))
			for i, k := range group {
				together[k] = true
				members[i] = waiting[k].ID
			}
			if err := s.openIncident(ctx, room, members); err != nil {
				return err
			}
		}
	}
	// Alone: the wait leaves time to recognise a room incident (decision D2).
	wait := time.Duration(*current.setting(&room, Unreachable).Minutes) * time.Minute
	for i, c := range waiting {
		if !together[i] && s.clock.Now().Sub(c.LostAt) > wait {
			if err := s.apply(ctx, current, c, Unreachable, open, Details{}); err != nil {
				return err
			}
		}
	}
	return nil
}

func split(readings []ingest.Reading) (ram, temperature []sample) {
	for _, r := range readings {
		if r.RAM != nil {
			ram = append(ram, sample{r.At, float64(*r.RAM)})
		}
		if r.Temperature != nil {
			temperature = append(temperature, sample{r.At, float64(*r.Temperature)})
		}
	}
	return ram, temperature
}

func value(samples []sample) Details {
	if len(samples) == 0 {
		return Details{}
	}
	return Details{Value: number(round(samples[len(samples)-1].value))}
}

// fullest returns the fullest volume, using the latest value of each.
func fullest(days []ingest.VolumeDay) (best ingest.VolumeDay, ok bool) {
	latest := map[string]ingest.VolumeDay{}
	for _, d := range days { // in order of time
		latest[d.Volume] = d
	}
	for _, d := range latest {
		if !ok || d.Percent > best.Percent || d.Percent == best.Percent && d.Volume < best.Volume {
			best, ok = d, true
		}
	}
	return best, ok
}

func round(v float64) float64 { return math.Round(v*10) / 10 }
