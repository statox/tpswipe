package touch

// maxSlots bounds the slot table so a bogus slot value cannot grow it.
const maxSlots = 64

// Point is a finger position in device units.
type Point struct{ X, Y int32 }

// Frame is the set of active contacts, ordered by slot number.
type Frame struct{ Contacts []Point }

type slot struct {
	active bool
	pos    Point
}

// Decoder is a multitouch protocol B state machine. The zero value is ready
// to use.
type Decoder struct {
	slots    [maxSlots]slot
	cur      int
	skipping bool // after SYN_DROPPED, until the next SYN_REPORT
}

// Feed consumes one event. It returns a frame and true on SYN_REPORT and on
// SYN_DROPPED (an empty frame), and false otherwise.
func (d *Decoder) Feed(e RawEvent) (Frame, bool) {
	if e.Type == EvSyn {
		switch e.Code {
		case SynDropped:
			*d = Decoder{skipping: true}
			return Frame{}, true
		case SynReport:
			d.skipping = false
			return d.frame(), true
		}
		return Frame{}, false
	}
	if d.skipping || e.Type != EvAbs {
		return Frame{}, false
	}
	switch e.Code {
	case AbsMTSlot:
		d.cur = int(e.Value)
	case AbsMTTrackingID:
		if s := d.slot(); s != nil {
			s.active = e.Value != -1
		}
	case AbsMTPositionX:
		if s := d.slot(); s != nil {
			s.pos.X = e.Value
		}
	case AbsMTPositionY:
		if s := d.slot(); s != nil {
			s.pos.Y = e.Value
		}
	}
	return Frame{}, false
}

// slot returns the current slot, or nil when the index is out of range.
func (d *Decoder) slot() *slot {
	if d.cur < 0 || d.cur >= maxSlots {
		return nil
	}
	return &d.slots[d.cur]
}

func (d *Decoder) frame() Frame {
	var f Frame
	for _, s := range d.slots {
		if s.active {
			f.Contacts = append(f.Contacts, s.pos)
		}
	}
	return f
}
