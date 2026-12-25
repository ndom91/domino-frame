package main

import (
	"image"
	"log"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const (
	// A slow pan moves about a tenth of a pixel per frame, so more frames look no
	// smoother. On a Pi 4, 60 a second draws 0.2 W more and runs it hotter.
	frameRate = 30

	// How long one photo takes to dissolve into the next.
	crossfadeDuration = 1500 * time.Millisecond

	// Time a pan keeps in reserve for a next photo that is slow to load, so it
	// doesn't come to a halt first.
	panReserve = 3 * time.Second

	// Rows of a photo sent to the GPU per frame. A whole photo at once takes long
	// enough to drop frames.
	uploadRows = 128
)

// Renderer draws the slideshow and handles taps and keys. Ebitengine calls its
// methods from a single goroutine, once per frame.
type Renderer struct {
	slideshow *Slideshow
	overscan  float64 // 0 shows whole photos without a pan
	stats     *frameStats

	screen    image.Point
	decoded   chan *image.RGBA // the most recently requested photo
	uploading *upload
	outgoing  *slide
	showing   *slide
	reverse   bool // direction of the next pan
}

// slide is a photo on screen.
type slide struct {
	texture *ebiten.Image
	place   image.Rectangle // where it sits on screen, which never moves
	shownAt time.Time
	reverse bool
}

// upload is a photo on its way to the GPU.
type upload struct {
	photo   *image.RGBA
	texture *ebiten.Image
	row     int
}

func NewRenderer(slideshow *Slideshow, pan, showStats bool) *Renderer {
	r := &Renderer{slideshow: slideshow}
	if pan {
		r.overscan = panOverscan
	}
	if showStats {
		r.stats = &frameStats{}
	}
	return r
}

// Run opens the window and blocks until it is closed.
func (r *Renderer) Run(windowed bool) error {
	ebiten.SetWindowTitle("Domino Frame")
	ebiten.SetWindowSize(1024, 600)
	ebiten.SetFullscreen(!windowed)
	ebiten.SetCursorMode(ebiten.CursorModeHidden)

	// Ebitengine has deprecated drawing on request, but its replacement still
	// presents every screen refresh, which is most of the cost. Input is handled
	// right away, without waiting for the next tick.
	ebiten.SetFPSMode(ebiten.FPSModeVsyncOffMinimum)
	go func() {
		for range time.Tick(time.Second / frameRate) {
			ebiten.ScheduleFrame()
		}
	}()
	return ebiten.RunGame(r)
}

func (r *Renderer) Layout(width, height int) (int, int) {
	r.screen = image.Pt(width, height)
	return width, height
}

func (r *Renderer) Update() error {
	now := time.Now()

	// X11 turns taps into clicks, so this covers the touchscreen too.
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		if x, _ := ebiten.CursorPosition(); x < r.screen.X/2 {
			r.step(now, -1)
		} else {
			r.step(now, 1)
		}
	}
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyEscape):
		return ebiten.Termination
	case inpututil.IsKeyJustPressed(ebiten.KeyLeft):
		r.step(now, -1)
	case inpututil.IsKeyJustPressed(ebiten.KeyRight), r.slideshow.Due(now):
		r.step(now, 1)
	}

	r.load()
	r.transition(now)
	return nil
}

// step moves the slideshow and starts loading the photo it lands on.
func (r *Renderer) step(now time.Time, by int) {
	path := r.slideshow.Step(now, by)
	if path == "" {
		return
	}

	// A new channel per photo drops the result of a decode that is still running
	// for an earlier one.
	decoded := make(chan *image.RGBA, 1)
	r.decoded = decoded
	limit := scaled(r.screen, (1+r.overscan)*panSupersampling)
	go func() {
		photo, err := decodePhoto(path, limit)
		if err != nil {
			log.Printf("Failed to decode %s: %v", path, err)
			return
		}
		decoded <- photo
	}()
}

// load moves the next photo to the GPU, a few rows at a time.
func (r *Renderer) load() {
	select {
	case photo := <-r.decoded:
		if r.uploading != nil {
			r.uploading.texture.Deallocate()
		}
		size := photo.Bounds().Size()
		// Unmanaged keeps it out of Ebitengine's shared texture atlas, which would
		// have to be copied when it grows.
		texture := ebiten.NewImageWithOptions(image.Rectangle{Max: size}, &ebiten.NewImageOptions{Unmanaged: true})
		r.uploading = &upload{photo: photo, texture: texture}
	default:
	}

	u := r.uploading
	if u == nil || u.done() {
		return
	}
	bounds := u.photo.Bounds()
	end := min(u.row+uploadRows, bounds.Max.Y)
	rows := image.Rect(0, u.row, bounds.Max.X, end)
	u.texture.SubImage(rows).(*ebiten.Image).WritePixels(u.photo.Pix[u.row*u.photo.Stride : end*u.photo.Stride])
	u.row = end
}

func (u *upload) done() bool {
	return u.row == u.photo.Bounds().Max.Y
}

// transition ends a finished crossfade, and starts one once a photo is ready.
func (r *Renderer) transition(now time.Time) {
	if r.outgoing != nil && now.Sub(r.showing.shownAt) >= crossfadeDuration {
		r.outgoing.texture.Deallocate()
		r.outgoing = nil
	}
	if r.outgoing != nil || r.uploading == nil || !r.uploading.done() {
		return
	}

	texture := r.uploading.texture
	size := texture.Bounds().Size()
	placeSize := scaled(size, fitScale(size, r.screen))
	corner := r.screen.Sub(placeSize).Div(2)
	r.outgoing = r.showing
	r.showing = &slide{
		texture: texture,
		place:   image.Rectangle{Min: corner, Max: corner.Add(placeSize)},
		shownAt: now,
		reverse: r.reverse,
	}
	r.uploading = nil
	r.reverse = !r.reverse
}

func (r *Renderer) Draw(screen *ebiten.Image) {
	now := time.Now()
	if r.stats != nil {
		r.stats.frame(now)
	}
	if r.showing == nil {
		return
	}

	fade := min(1, now.Sub(r.showing.shownAt).Seconds()/crossfadeDuration.Seconds())
	fade = fade * fade * (3 - 2*fade) // ease in and out
	if r.outgoing != nil {
		r.drawSlide(screen, r.outgoing, now, 1-fade)
	}
	r.drawSlide(screen, r.showing, now, fade)
}

func (r *Renderer) drawSlide(screen *ebiten.Image, s *slide, now time.Time, brightness float64) {
	duration := r.slideshow.interval + crossfadeDuration + panReserve
	v := panView(s.texture.Bounds().Size(), r.overscan, now.Sub(s.shownAt).Seconds()/duration.Seconds(), s.reverse)

	// The photo's place on screen stays fixed and the visible part of it moves.
	// Moving the photo instead would stutter, because Ebitengine snaps screen
	// positions to a third of a pixel. It doesn't snap texture positions.
	level := float32(brightness)
	corner := func(x, y int, textureX, textureY float64) ebiten.Vertex {
		return ebiten.Vertex{
			DstX: float32(x), DstY: float32(y),
			SrcX: float32(textureX), SrcY: float32(textureY),
			ColorR: level, ColorG: level, ColorB: level, ColorA: level,
		}
	}
	screen.DrawTriangles(
		[]ebiten.Vertex{
			corner(s.place.Min.X, s.place.Min.Y, v.x0, v.y0),
			corner(s.place.Max.X, s.place.Min.Y, v.x1, v.y0),
			corner(s.place.Min.X, s.place.Max.Y, v.x0, v.y1),
			corner(s.place.Max.X, s.place.Max.Y, v.x1, v.y1),
		},
		[]uint16{0, 1, 2, 1, 3, 2},
		s.texture,
		&ebiten.DrawTrianglesOptions{
			Filter:         ebiten.FilterLinear,
			ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha,
			// Adding the two photos keeps the brightness even through a crossfade.
			Blend: ebiten.BlendLighter,
		},
	)
}
