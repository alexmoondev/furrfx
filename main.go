package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed dist
var web embed.FS

const title = "FurrFX · Приколы для рабочего стола"

var languages = []string{"RU", "EU", "PL", "ES", "DE"}
var titles = map[string]string{"RU": title, "EU": "FurrFX · Desktop fun", "PL": "FurrFX · Zabawa na pulpicie", "ES": "FurrFX · Diversión en el escritorio", "DE": "FurrFX · Spaß auf dem Desktop"}

func langPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "FurrFX", "language")
}

func init() {
	runtime.LockOSThread()
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		reportError(err.Error())
		os.Exit(1)
	}
}

// Each overlay and its timer belong to the same native event loop.
type desktop interface {
	open() (*canvas, error)
	present(*canvas)
	input() pointer
	close()
}

type player struct {
	desktop  desktop
	dispatch func(func())
	scene    scene
	screen   *canvas
	timer    *time.Timer
	last     time.Time
	trail    trail
	pet      companion
	panel    panel
}

const requestClose = "window.dispatchEvent(new Event('furrfx-close'))"

var trayLabels = map[string][2]string{
	"RU": {"Открыть настройки", "Закрыть программу"},
	"EU": {"Open settings", "Quit FurrFX"},
	"PL": {"Otwórz ustawienia", "Zamknij program"},
	"ES": {"Abrir ajustes", "Salir de FurrFX"},
	"DE": {"Einstellungen öffnen", "FurrFX beenden"},
}

// Panel callbacks always run on the thread that owns the settings window.
type panel struct {
	dispatch func(func())
	setLang  func(string)
	ready    bool
	hide     func() bool
	quit     func()
}

func (u *panel) language(code string) {
	if u.setLang != nil {
		u.dispatch(func() { u.setLang(code) })
	}
}

func (u *panel) command(w http.ResponseWriter, r *http.Request) {
	var cmd string
	if u.dispatch == nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 32)).Decode(&cmd) != nil {
		http.Error(w, "window", http.StatusBadRequest)
		return
	}
	switch cmd {
	case "ready":
		u.dispatch(func() { u.ready = true })
	case "hide":
		ok := make(chan bool, 1)
		u.dispatch(func() { ok <- u.ready && u.hide() })
		select {
		case success := <-ok:
			if !success {
				http.Error(w, "tray", http.StatusServiceUnavailable)
				return
			}
		case <-r.Context().Done():
			return
		}
	case "quit":
		w.WriteHeader(http.StatusNoContent)
		http.NewResponseController(w).Flush()
		u.dispatch(u.quit)
		return
	default:
		http.Error(w, "window", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p *player) stop() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.screen != nil {
		p.desktop.close()
		p.screen = nil
	}
	p.scene = scene{}
	p.trail = trail{}
	p.pet = companion{}
}

func (p *player) apply(s settings, sprite *animation, pack *pack) error {
	if !s.Active && !s.Trail && !s.Pet {
		p.stop()
		return nil
	}
	if p.screen == nil {
		screen, err := p.desktop.open()
		if err != nil {
			return err
		}
		p.screen = screen
		p.last = time.Now()
	}
	if !s.Pet {
		pack = nil
	}
	p.pet.configure(pack, s.Lang, p.screen.w, p.screen.h)
	if p.scene.Trail != s.Trail || p.scene.TrailColor != s.TrailColor || p.scene.TrailLength != s.TrailLength || p.scene.Eco != s.Eco {
		p.trail.reset(s)
	}
	p.scene.configure(s, sprite, p.screen.w, p.screen.h)
	if p.timer == nil {
		p.tick()
	}
	return nil
}

func (p *player) tick() {
	if p.screen == nil {
		return
	}
	now := time.Now()
	dt := min(now.Sub(p.last).Seconds(), 0.15)
	p.screen.hit = image.Rectangle{}
	wasTracking := p.screen.track
	p.screen.track = !p.scene.Active
	if p.scene.Active {
		p.scene.draw(p.screen, dt)
	} else {
		p.screen.begin()
	}
	if p.scene.Trail || p.scene.Pet {
		m := p.desktop.input()
		if p.scene.Trail {
			p.trail.draw(p.screen, m.pos)
		}
		if p.scene.Pet {
			p.pet.draw(p.screen, m, dt)
		}
	}
	p.last = now
	if !wasTracking || !p.screen.unchanged() {
		p.desktop.present(p.screen)
	}
	interval := time.Second / time.Duration(p.scene.fps())
	// Ignore queued callbacks from a previous run after a rapid stop/start.
	screen := p.screen
	p.timer = time.AfterFunc(max(time.Millisecond, interval-time.Since(now)), func() {
		p.dispatch(func() {
			if p.screen == screen {
				p.tick()
			}
		})
	})
}

type control struct {
	mu     sync.Mutex
	sprite *animation
	player *player
	pack   *pack
	packID string
}

const maxFile = 12 << 20

func (c *control) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/window" {
		c.player.panel.command(w, r)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var err error
	switch r.URL.Path {
	case "/export":
		var id string
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&id) != nil || c.pack == nil || id != c.packID {
			err = fs.ErrInvalid
			break
		}
		name, e := c.pack.exportPictures(packDir(), id)
		if e != nil {
			err = e
			break
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"id": name})
		return
	case "/chibi":
		err = c.choosePack(w, r)
		if err == nil {
			return
		}
	case "/language":
		var lang string
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32)).Decode(&lang) != nil || !slices.Contains(languages, lang) {
			err = fs.ErrInvalid
			break
		}
		c.player.panel.language(lang)
		path := langPath()
		if path == "" || os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte(lang), 0600) != nil {
			err = errors.New("language")
		}
	case "/image":
		data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, maxFile))
		if e != nil {
			err = errors.New("Не удалось прочитать файл. Максимальный размер — 12 МБ.")
			break
		}
		img, e := decode(data)
		if e != nil {
			err = e
			break
		}
		// Supply a small static preview so paused GIFs use no animation CPU.
		first := img.frames[0]
		bgra(first)
		w.Header().Set("Content-Type", "image/png")
		e = png.Encode(w, first)
		bgra(first)
		if e == nil {
			c.sprite = img
		}
		return
	case "/settings":
		var s settings
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&s) != nil || !s.valid() {
			err = errors.New("Проверьте параметры эффекта.")
		} else if s.Pet && c.pack == nil {
			err = errors.New("conf.yml")
		} else if s.Mode == "image" && c.sprite == nil {
			err = errors.New("Сначала выберите картинку или GIF.")
		} else {
			result := make(chan error, 1)
			sprite := c.sprite
			pack := c.pack
			c.player.dispatch(func() { result <- c.player.apply(s, sprite, pack) })
			select {
			case err = <-result:
			case <-r.Context().Done():
				return
			}
		}
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Only the embedded page knows the per-launch path. No filesystem routes.
func serve(p *player) (string, func(), error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	origin := "http://" + ln.Addr().String()
	prefix := "/" + rand.Text()
	root, _ := fs.Sub(web, "dist")
	static := http.FileServer(http.FS(root))
	c := &control{player: p}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		if r.Host != ln.Addr().String() || !strings.HasPrefix(r.URL.Path, prefix+"/") {
			http.NotFound(w, r)
			return
		}
		r.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
		if r.Method == "POST" && r.Header.Get("Origin") == origin {
			c.handle(w, r)
			return
		}
		if r.Method == "GET" {
			if r.URL.Path == "/catalog" {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]any{"ids": packIDs(), "dir": packDir()})
				return
			}
			if r.URL.Path == "/language" {
				lang, _ := os.ReadFile(langPath())
				code := string(lang)
				if !slices.Contains(languages, code) {
					code = "RU"
				}
				p.panel.language(code)
				json.NewEncoder(w).Encode(code)
				return
			}
			static.ServeHTTP(w, r)
			return
		}
		http.Error(w, "Forbidden", 403)
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second}
	go srv.Serve(ln)
	return origin + prefix + "/", func() { srv.Close() }, nil
}
