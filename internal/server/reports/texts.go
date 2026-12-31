package reports

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type texts struct {
	Lang                                                                            string
	Title, Period, MadeAt, WholeSchool, Room, Rooms                                 string
	Computers, Alerts, Critical, Incidents, Opened, Closed, Repaired, StillOpen     string
	RepairTime, RepairTimeNote, Hours, Days, LessThanHour, None                     string
	AlertKinds, TicketKinds, Weakest, WeakestNote, Computer, Tickets, Score, Count  string
	TicketList, Number, Problem, Priority, State, Result, OpenedAt, ClosedAt, Empty string
	Fleet, System, CPU, Memory, Disk, Year, Unknown, Summary, Page                  string
	Kinds, Rules, Statuses, Outcomes                                                map[string]string
	Months                                                                          [12]string
}

var languages = map[string]texts{
	"fr": {
		Lang: "fr", Title: "Rapport des salles informatiques", Period: "Période", MadeAt: "Rapport créé le", WholeSchool: "Toutes les salles",
		Room: "Salle", Rooms: "Par salle", Computers: "Postes", Alerts: "Alertes", Critical: "dont critiques", Incidents: "Incidents de salle",
		Opened: "Tickets ouverts", Closed: "Tickets fermés", Repaired: "Pannes réparées", StillOpen: "Encore ouverts à la fin",
		RepairTime: "Délai de réparation", RepairTimeNote: "Délai médian : la moitié des pannes ont été réparées plus vite.",
		Hours: "h", Days: "j", LessThanHour: "Moins d'1 h", None: "–",
		AlertKinds: "Alertes par type", TicketKinds: "Tickets ouverts par problème", Weakest: "Postes à surveiller",
		WeakestNote: "Postes avec le plus de tickets et d'alertes pendant la période. Score de santé au jour du rapport, sur 100.",
		Computer:    "Poste", Tickets: "Tickets", Score: "Santé", Count: "Nombre",
		TicketList: "Tickets", Number: "N°", Problem: "Problème", Priority: "Priorité", State: "État", Result: "Résultat",
		OpenedAt: "Ouvert le", ClosedAt: "Fermé le", Empty: "Rien à signaler pendant cette période.",
		Fleet: "Parc", System: "Système", CPU: "Processeur", Memory: "Mémoire (Go)", Disk: "Disques", Year: "Année d'achat",
		Unknown: "Non disponible", Summary: "Résumé", Page: "Page",
		Kinds: map[string]string{"screen": "Écran", "input": "Clavier ou souris", "no_boot": "Ne démarre pas", "disk": "Disque", "network": "Réseau", "other": "Autre problème"},
		Rules: map[string]string{
			"disk_full": "Disque plein", "ram_high": "Mémoire saturée", "temp_high": "Processeur trop chaud", "temp_abnormal": "Température inhabituelle",
			"disk_forecast": "Disque bientôt plein", "smart_failing": "Panne de disque annoncée", "hardware_changed": "Composant changé", "unreachable": "Poste injoignable",
		},
		Statuses: map[string]string{"open": "À traiter", "in_progress": "En cours", "closed": "Fermé"},
		Outcomes: map[string]string{"fixed": "Panne réparée", "no_fault": "Pas de panne"},
		Months:   [12]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
	},
	"ar": {
		Lang: "ar", Title: "تقرير القاعات المعلوماتية", Period: "الفترة", MadeAt: "تاريخ إنشاء التقرير", WholeSchool: "كل القاعات",
		Room: "القاعة", Rooms: "حسب القاعة", Computers: "الحواسيب", Alerts: "الإنذارات", Critical: "منها خطيرة", Incidents: "أعطال القاعات",
		Opened: "التذاكر المفتوحة", Closed: "التذاكر المغلقة", Repaired: "الأعطال المُصلحة", StillOpen: "بقيت مفتوحة",
		RepairTime: "مدة الإصلاح", RepairTimeNote: "المدة الوسيطة: تم إصلاح نصف الأعطال في وقت أقصر.",
		Hours: "ساعة", Days: "يوم", LessThanHour: "أقل من ساعة", None: "–",
		AlertKinds: "الإنذارات حسب النوع", TicketKinds: "التذاكر المفتوحة حسب المشكلة", Weakest: "حواسيب تحتاج إلى متابعة",
		WeakestNote: "الحواسيب التي سجلت أكبر عدد من التذاكر والإنذارات خلال الفترة. نقطة الصحة يوم إنشاء التقرير، من 100.",
		Computer:    "الحاسوب", Tickets: "التذاكر", Score: "الصحة", Count: "العدد",
		TicketList: "التذاكر", Number: "الرقم", Problem: "المشكلة", Priority: "الأولوية", State: "الحالة", Result: "النتيجة",
		OpenedAt: "تاريخ الفتح", ClosedAt: "تاريخ الإغلاق", Empty: "لا شيء يُذكر خلال هذه الفترة.",
		Fleet: "الأجهزة", System: "النظام", CPU: "المعالج", Memory: "الذاكرة (غ.ب)", Disk: "الأقراص", Year: "سنة الشراء",
		Unknown: "غير متوفر", Summary: "ملخص", Page: "صفحة",
		Kinds: map[string]string{"screen": "الشاشة", "input": "لوحة المفاتيح أو الفأرة", "no_boot": "لا يشتغل", "disk": "القرص", "network": "الشبكة", "other": "مشكلة أخرى"},
		Rules: map[string]string{
			"disk_full": "قرص ممتلئ", "ram_high": "ذاكرة ممتلئة", "temp_high": "معالج شديد الحرارة", "temp_abnormal": "حرارة غير معتادة",
			"disk_forecast": "قرص سيمتلئ قريبًا", "smart_failing": "إنذار بعطل في القرص", "hardware_changed": "تغيّر أحد المكونات", "unreachable": "حاسوب لا يستجيب",
		},
		Statuses: map[string]string{"open": "في انتظار المعالجة", "in_progress": "قيد المعالجة", "closed": "مغلقة"},
		Outcomes: map[string]string{"fixed": "تم إصلاح العطل", "no_fault": "لا يوجد عطل"},
		// Names used in Morocco.
		Months: [12]string{"يناير", "فبراير", "مارس", "أبريل", "ماي", "يونيو", "يوليوز", "غشت", "شتنبر", "أكتوبر", "نونبر", "دجنبر"},
	},
}

func (t texts) date(at time.Time) string {
	return fmt.Sprintf("%d %s %d", at.Day(), t.Months[at.Month()-1], at.Year())
}

// duration is short: hours up to two days, then days.
func (t texts) duration(hours *float64) string {
	switch {
	case hours == nil:
		return t.None
	case *hours < 1:
		return t.LessThanHour
	case *hours < 48:
		return fmt.Sprintf("%.0f %s", math.Round(*hours), t.Hours)
	default:
		return fmt.Sprintf("%.0f %s", math.Round(*hours/24), t.Days)
	}
}

func (t texts) period(r Report, location *time.Location) string {
	first, last := r.Since.In(location), r.Until.In(location).AddDate(0, 0, -1)
	if first.Equal(last) {
		return t.date(first)
	}
	return t.date(first) + " – " + t.date(last)
}

func (t texts) place(r Report) string {
	if r.Room == nil {
		return t.WholeSchool
	}
	return r.Room.Name
}

func fileName(r Report, location *time.Location, extension string) string {
	parts := []string{"labpulse"}
	if r.Room != nil {
		parts = append(parts, r.Room.Code) // letters and digits only
	}
	parts = append(parts, r.Since.In(location).Format("2006-01-02"), r.Until.In(location).AddDate(0, 0, -1).Format("2006-01-02"))
	return strings.Join(parts, "_") + "." + extension
}
