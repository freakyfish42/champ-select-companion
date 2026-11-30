package main

// The objective countdown: a small box at the top middle of the game, from a minute before each neutral
// objective's fixed first spawn (core.Objectives) until a few seconds after. It follows the game clock only.
// Like the card and the skill marker it never takes focus, lets every click through and sends nothing to the game.

import (
	"log"
	"math"
	"sync"
	"time"
	"unsafe"

	"github.com/freakyfish42/champ-select-companion/core"
	"golang.org/x/sys/windows"
)

var (
	pBeginPaint   = user32.NewProc("BeginPaint")
	pEndPaint     = user32.NewProc("EndPaint")
	pDrawTextW    = user32.NewProc("DrawTextW")
	pCreateFontW  = gdi32.NewProc("CreateFontW")
	pSelectObject = gdi32.NewProc("SelectObject")
	pSetTextColor = gdi32.NewProc("SetTextColor")
	pSetBkMode    = gdi32.NewProc("SetBkMode")
)

const (
	wmPaint        = 0x000F
	dtCenter       = 0x01
	dtVCenter      = 0x04
	dtSingleLine   = 0x20
	bkTransparent  = 1
	cdBackground   = 0x00140D08 // dark blue-black (0x00BBGGRR)
	cdText         = 0x0078C8F0 // warm gold
	cdTextSoon     = 0x00808CFF // soft red for the last 10 seconds
	cdTextUp       = 0x0090E6A0 // green once it's up
	cdTextBuy      = 0x0050D7FF // bright gold: something in your build is affordable
	objectiveTopAt = 0.035      // the box's top, down from the game's top, in game heights
)

type objectiveBox struct {
	mu     sync.Mutex
	win    uintptr
	bg     uintptr
	font   uintptr
	fontH  int32
	text   string
	colour uint32
}

var objective = &objectiveBox{}

// objectivePaint draws the box (called from markerProc for this window's WM_PAINT, on the UI thread).
func objectivePaint(h uintptr) {
	var ps [72]byte // PAINTSTRUCT; the device context is its first field
	hdc, _, _ := pBeginPaint.Call(h, uintptr(unsafe.Pointer(&ps[0])))
	if hdc == 0 {
		return
	}
	defer pEndPaint.Call(h, uintptr(unsafe.Pointer(&ps[0])))
	objective.mu.Lock()
	text, colour, font, bg := objective.text, objective.colour, objective.font, objective.bg
	objective.mu.Unlock()
	var r rect
	pGetClientRectW.Call(h, uintptr(unsafe.Pointer(&r)))
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), bg)
	if text == "" || font == 0 {
		return
	}
	old, _, _ := pSelectObject.Call(hdc, font)
	pSetBkMode.Call(hdc, bkTransparent)
	pSetTextColor.Call(hdc, uintptr(colour))
	t, _ := windows.UTF16FromString(text)
	pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&t[0])), uintptr(len(t)-1), uintptr(unsafe.Pointer(&r)), dtCenter|dtVCenter|dtSingleLine)
	pSelectObject.Call(hdc, old)
}

// makeObjective creates the window, hidden, with the marker's window class. Call it on the UI thread after
// makeMarker.
func makeObjective(inst uintptr, cls *uint16) {
	h, _, err := pCreateWindowExW.Call(markerEx(false), uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(cls)),
		wsPopup, 0, 0, 200, 40, 0, 0, inst, 0)
	if h == 0 {
		log.Printf("objective countdown: create window: %v", err)
		return
	}
	bg, _, _ := pCreateSolidBrush.Call(cdBackground)
	objective.mu.Lock()
	objective.win, objective.bg = h, bg
	objective.mu.Unlock()
}

// setFont makes the font for a box height (once per size).
func (o *objectiveBox) setFont(px int32) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.font != 0 && o.fontH == px {
		return
	}
	face, _ := windows.UTF16PtrFromString("Segoe UI Semibold")
	f, _, _ := pCreateFontW.Call(uintptr(-px), 0, 0, 0, 600, 0, 0, 0, 1 /*DEFAULT_CHARSET*/, 0, 0, 5 /*CLEARTYPE_QUALITY*/, 0, uintptr(unsafe.Pointer(face)))
	if f == 0 {
		return
	}
	if o.font != 0 {
		pDeleteObject.Call(o.font)
	}
	o.font, o.fontH = f, px
}

// objectiveRect: centred at the top of the game, sized by its height like League's own HUD, and wide enough for
// the text (item names can be long).
func objectiveRect(game rect, chars int) rect {
	h := float64(game.Bottom - game.Top)
	bw, bh := math.Round(h*0.36), math.Round(h*0.055)
	if need := math.Round(float64(chars)*0.56*0.58*bh + bh); need > bw {
		bw = math.Min(need, float64(game.Right-game.Left)*0.9)
	}
	mid := float64(game.Left+game.Right) / 2
	l := int32(math.Round(mid - bw/2))
	t := game.Top + int32(math.Round(h*objectiveTopAt))
	return rect{Left: l, Top: t, Right: l + int32(bw), Bottom: t + int32(bh)}
}

// objectiveLoop reads the game clock about once a second while a game with the card runs, and shows the
// countdown when an objective is within a minute of its first spawn.
func (a *App) objectiveLoop() {
	var clock float64     // game time at the last read
	var clockAt time.Time // when it was read
	var last string
	shaped := rect{}
	for {
		objective.mu.Lock()
		win := objective.win
		objective.mu.Unlock()
		if win == 0 {
			time.Sleep(time.Second)
			continue
		}
		a.mu.Lock()
		clockOn := a.inGame && a.cardReady() // the card uses the clock too (first clear until 5:00)
		on := clockOn && !a.cardHidden && !a.cfg.ObjectivesOff && a.queue != "Swiftplay"
		// "you can afford it": a few seconds' banner in the same box when nothing is counting down (see checkBuy)
		buyText := ""
		if clockOn && !a.cardHidden && !a.cfg.BuyOff && time.Now().Before(a.buyBannerUntil) {
			buyText = a.buyBanner
		}
		live := a.live
		panel := a.hwnd
		a.mu.Unlock()
		if clockOn && live != nil && time.Since(clockAt) > time.Second {
			if t, err := live.GameTime(); err == nil {
				first := clockAt.IsZero()
				clock, clockAt = t, time.Now()
				a.mu.Lock()
				a.clock, a.clockAt = clock, clockAt
				a.mu.Unlock()
				if first || (t >= 300 && t < 302) {
					go a.push() // the card drops the first clear at 5:00
				}
			}
		}
		g, fg := gameWindow(), foreground()
		gr, ok := clientRect(g)
		front := g != 0 && ok && !isIconic(g) && isVisible(g) && (fg == g || fg == panel)
		up := on && !clockAt.IsZero() && time.Since(clockAt) < 5*time.Second && front
		text := ""
		var o core.Objective
		var left float64
		if up {
			now := clock + time.Since(clockAt).Seconds()
			var show bool
			if o, left, show = core.Countdown(now); show {
				text = core.CountdownText(o, left)
			}
		}
		buying := false
		if text == "" && buyText != "" && front {
			text, buying = buyText, true // objectives win: the countdown is shown first
		}
		if text == "" {
			if isVisible(win) {
				hideWindow(win)
			}
			if !clockOn && !clockAt.IsZero() {
				clockAt = time.Time{} // a new game starts from a fresh clock
				a.mu.Lock()
				a.clock, a.clockAt = 0, time.Time{}
				a.mu.Unlock()
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}
		r := objectiveRect(gr, len([]rune(text)))
		if r != shaped {
			objective.setFont(int32(float64(r.Bottom-r.Top) * 0.58))
			round := uintptr(max32(8, (r.Bottom-r.Top)/3))
			rgn, _, _ := pCreateRoundRectRgn.Call(0, 0, uintptr(r.Right-r.Left+1), uintptr(r.Bottom-r.Top+1), round, round)
			pSetWindowRgn.Call(win, rgn, 1)
			shaped = r
		}
		colour := uint32(cdText)
		alpha := 215.0
		switch {
		case buying:
			colour = cdTextBuy
			alpha = 190 + 65*(0.5+0.5*math.Sin(2*math.Pi*time.Since(clockAt).Seconds()/1.2))
		case left <= 0:
			colour = cdTextUp
		case left <= 10: // the last ten seconds pulse
			colour = cdTextSoon
			alpha = 190 + 65*(0.5+0.5*math.Sin(2*math.Pi*time.Since(clockAt).Seconds()/0.8))
		}
		objective.mu.Lock()
		objective.text, objective.colour = text, colour
		objective.mu.Unlock()
		if text != last {
			pInvalidateRect.Call(win, 0, 1)
			last = text
		}
		pSetLayeredAttrs.Call(win, 0, uintptr(alpha), lwaAlpha)
		if cur, ok := windowRect(win); !ok || cur != r || !isVisible(win) {
			placeTopmost(win, r, true)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (a *App) setObjectivesOff(off bool) {
	a.mu.Lock()
	a.cfg.ObjectivesOff = off
	a.mu.Unlock()
	a.saveConfig()
}

func (a *App) setBuyOff(off bool) {
	a.mu.Lock()
	a.cfg.BuyOff = off
	a.mu.Unlock()
	a.saveConfig()
	a.forcePush()
}
