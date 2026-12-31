package tickets

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"labpulse/internal/server/devices"
	"labpulse/internal/server/platform"
)

// The page of the QR code is made here and not by the web interface: it must stay
// tiny, work on an old phone, and even without JavaScript.
//
//go:embed page
var pageFiles embed.FS

var reportPage = template.Must(template.ParseFS(pageFiles, "page/report.html"))

type texts struct {
	Lang, Dir, Other, OtherName                                                               string
	Title, Computer, Question, More, Photo, PhotoHint, Comment, Name, NameHint, Send, Sending string
	Thanks, ThanksText, Again, Unknown, UnknownText                                           string
	Kinds                                                                                     map[Kind]string
	Errors                                                                                    map[string]string
}

var languages = map[string]texts{
	"fr": {
		Lang: "fr", Dir: "ltr", Other: "ar", OtherName: "العربية",
		Title: "Signaler un problème", Computer: "Poste", Question: "Quel est le problème ?",
		More: "Ajouter une photo ou un commentaire (facultatif)", Photo: "Photo", PhotoHint: "Ne photographiez pas de personne.",
		Comment: "Commentaire", Name: "Votre nom", NameHint: "Effacé après 90 jours.", Send: "Envoyer", Sending: "Envoi…",
		Thanks: "Merci !", ThanksText: "Le problème est transmis au service informatique.", Again: "Signaler un autre problème",
		Unknown: "Ce code n'est plus valable", UnknownText: "Prévenez le service informatique directement.",
		Kinds: map[Kind]string{Screen: "Écran", Input: "Clavier ou souris", NoBoot: "Ne démarre pas", Other: "Autre problème"},
		Errors: map[string]string{
			"kind": "Choisissez d'abord un problème.", "large": "La photo dépasse 5 Mo. Envoyez sans photo ou choisissez-en une autre.",
			"photo": "Ce fichier n'est pas une photo JPEG ou PNG.", "many": "Beaucoup de signalements ont été reçus. Réessayez dans 10 minutes.",
			"long": "Le commentaire ou le nom est trop long.", "server": "L'envoi a échoué. Réessayez.",
		},
	},
	"ar": {
		Lang: "ar", Dir: "rtl", Other: "fr", OtherName: "Français",
		Title: "الإبلاغ عن مشكلة", Computer: "الحاسوب", Question: "ما هي المشكلة؟",
		More: "إضافة صورة أو تعليق (اختياري)", Photo: "صورة", PhotoHint: "لا تصوروا أي شخص.",
		Comment: "تعليق", Name: "اسمكم", NameHint: "يُحذف بعد 90 يومًا.", Send: "إرسال", Sending: "جارٍ الإرسال…",
		Thanks: "شكرًا!", ThanksText: "تم إرسال المشكلة إلى مصلحة المعلوميات.", Again: "الإبلاغ عن مشكلة أخرى",
		Unknown: "هذا الرمز لم يعد صالحًا", UnknownText: "أخبروا مصلحة المعلوميات مباشرة.",
		Kinds: map[Kind]string{Screen: "الشاشة", Input: "لوحة المفاتيح أو الفأرة", NoBoot: "لا يشتغل", Other: "مشكلة أخرى"},
		Errors: map[string]string{
			"kind": "اختاروا المشكلة أولًا.", "large": "حجم الصورة أكبر من 5 ميغابايت. أرسلوا دون صورة أو اختاروا أخرى.",
			"photo": "هذا الملف ليس صورة JPEG أو PNG.", "many": "وصلت بلاغات كثيرة. أعيدوا المحاولة بعد 10 دقائق.",
			"long": "التعليق أو الاسم طويل جدًا.", "server": "فشل الإرسال. أعيدوا المحاولة.",
		},
	},
}

type pageData struct {
	T       texts
	View    string // form, sent or unknown
	Label   string
	Kinds   []Kind
	Chosen  Kind
	Comment string
	Name    string
	Error   string
}

// Public is the only part of LabPulse open to people without an account.
type Public struct {
	svc        *Service
	trustProxy bool
}

// NewPublic builds the page.
func NewPublic(svc *Service, trustProxy bool) *Public { return &Public{svc, trustProxy} }

// Routes registers the page on full paths.
func (p *Public) Routes(r chi.Router) {
	r.Get("/r/report.css", asset("page/report.css", "text/css; charset=utf-8"))
	r.Get("/r/report.js", asset("page/report.js", "text/javascript; charset=utf-8"))
	r.Get("/r/{code}", p.show)
	r.Post("/r/{code}", p.receive)
}

func asset(name, contentType string) http.HandlerFunc {
	data, err := pageFiles.ReadFile(name)
	if err != nil {
		panic(err) // part of the program
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	}
}

func language(r *http.Request) texts {
	if t, ok := languages[r.URL.Query().Get("lang")]; ok {
		return t
	}
	// The first language that we have, in the order of the phone.
	for part := range strings.SplitSeq(r.Header.Get("Accept-Language"), ",") {
		if tag := strings.ToLower(strings.TrimSpace(part)); len(tag) >= 2 {
			if t, ok := languages[tag[:2]]; ok {
				return t
			}
		}
	}
	return languages["fr"]
}

func (p *Public) render(w http.ResponseWriter, r *http.Request, status int, d pageData) {
	d.T, d.Kinds = language(r), visitorKinds
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	// blob: is the chosen photo, that report.js makes smaller.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src blob:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	if err := reportPage.Execute(w, d); err != nil {
		slog.WarnContext(r.Context(), "report page", "error", err)
	}
}

func (p *Public) target(w http.ResponseWriter, r *http.Request) (devices.Target, bool) {
	t, err := p.svc.computers.ByQR(r.Context(), chi.URLParam(r, "code"))
	if errors.Is(err, devices.ErrNotFound) {
		p.render(w, r, http.StatusNotFound, pageData{View: "unknown"})
		return t, false
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "report page", "error", err)
		p.render(w, r, http.StatusInternalServerError, pageData{View: "unknown"})
		return t, false
	}
	return t, true
}

func (p *Public) show(w http.ResponseWriter, r *http.Request) {
	t, ok := p.target(w, r)
	if !ok {
		return
	}
	view := "form"
	if r.URL.Query().Has("sent") {
		view = "sent"
	}
	p.render(w, r, http.StatusOK, pageData{View: view, Label: t.Label})
}

// maxForm is how much is read, more than a photo may weigh: phones only show the
// answer once they have sent everything. The same limit is in the Caddyfile.
const maxForm = 30 << 20

func (p *Public) receive(w http.ResponseWriter, r *http.Request) {
	t, ok := p.target(w, r)
	if !ok {
		return
	}
	// A photo may take a while on a weak Wi-Fi.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(90 * time.Second))
	in, err := readReport(w, r)
	if err == nil {
		// Not cancelled when the phone leaves the network just after sending.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
		defer cancel()
		err = p.svc.Report(ctx, chi.URLParam(r, "code"), platform.ClientIP(r, p.trustProxy), in)
	}
	if err == nil {
		// A redirection, so that reloading the page does not send it again.
		http.Redirect(w, r, "/r/"+url.PathEscape(chi.URLParam(r, "code"))+"?sent&lang="+language(r).Lang, http.StatusSeeOther)
		return
	}
	d := pageData{View: "form", Label: t.Label, Chosen: in.Kind, Comment: in.Comment, Name: in.Name}
	status := http.StatusUnprocessableEntity
	switch {
	case errors.Is(err, ErrPhotoTooLarge):
		status, d.Error = http.StatusRequestEntityTooLarge, "large"
	case errors.Is(err, ErrPhotoInvalid):
		d.Error = "photo"
	case errors.Is(err, ErrTooMany):
		status, d.Error = http.StatusTooManyRequests, "many"
	case errors.Is(err, ErrInvalid) && in.Kind == "":
		d.Error = "kind"
	case errors.Is(err, ErrInvalid):
		d.Error = "long"
	default:
		slog.ErrorContext(r.Context(), "report not saved", "error", err)
		status, d.Error = http.StatusInternalServerError, "server"
	}
	p.render(w, r, status, d)
}

// readReport reads the whole form even when the photo is refused, so that the
// texts can be shown again.
func readReport(w http.ResponseWriter, r *http.Request) (VisitorReport, error) {
	var in VisitorReport
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	parts, err := r.MultipartReader()
	if err != nil {
		return in, ErrInvalid
	}
	var refused error
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			return in, refused
		}
		var data []byte
		if err == nil {
			data, err = io.ReadAll(io.LimitReader(part, maxPhotoBytes+1))
		}
		if err == nil && len(data) > maxPhotoBytes {
			data, refused = nil, ErrPhotoTooLarge
			_, err = io.Copy(io.Discard, part)
		}
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return in, ErrPhotoTooLarge
		}
		if err != nil {
			return in, ErrInvalid
		}
		switch part.FormName() {
		case "kind":
			in.Kind = Kind(data)
		case "comment":
			in.Comment = string(data)
		case "name":
			in.Name = string(data)
		case "photo":
			in.Photo = data
		}
	}
}
