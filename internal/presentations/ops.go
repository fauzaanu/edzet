package presentations

import (
	"fmt"
	"slices"
	"strings"
)

// MaxSlides bounds one deck so a runaway edit cannot grow a file without limit.
const MaxSlides = 500

// Index returns the position of the slide with the given ID, or -1.
func (d *Deck) Index(id string) int {
	return slices.IndexFunc(d.Slides, func(s Slide) bool { return s.ID == id })
}

// Locate resolves a slide by ID, or by 1-based number when the ID is empty.
func (d *Deck) Locate(id string, number int) (int, error) {
	if id != "" {
		if i := d.Index(id); i >= 0 {
			return i, nil
		}
		return -1, fmt.Errorf("slide %q was not found", id)
	}
	if number >= 1 && number <= len(d.Slides) {
		return number - 1, nil
	}
	return -1, fmt.Errorf("slide number must be 1 to %d", len(d.Slides))
}

// Insert adds a slide at a 0-based position, or at the end when position is
// negative or past the end, and returns its index.
func (d *Deck) Insert(slide Slide, position int) (int, error) {
	if len(d.Slides) >= MaxSlides {
		return -1, fmt.Errorf("a deck holds at most %d slides", MaxSlides)
	}
	if position < 0 || position > len(d.Slides) {
		position = len(d.Slides)
	}
	if slide.ID == "" || d.Index(slide.ID) >= 0 {
		slide.ID = NewID()
	}
	d.Slides = slices.Insert(d.Slides, position, slide)
	d.Normalize()
	return position, nil
}

// Duplicate copies the slide at index right after it, with new IDs.
func (d *Deck) Duplicate(index int) (int, error) {
	if index < 0 || index >= len(d.Slides) {
		return -1, fmt.Errorf("slide index out of range")
	}
	copy := cloneSlide(d.Slides[index])
	copy.ID = ""
	return d.Insert(copy, index+1)
}

// Delete removes the slide at index.
func (d *Deck) Delete(index int) error {
	if index < 0 || index >= len(d.Slides) {
		return fmt.Errorf("slide index out of range")
	}
	d.Slides = slices.Delete(d.Slides, index, index+1)
	return nil
}

// Reorder puts the slides in the order of ids, which must name every slide once.
func (d *Deck) Reorder(ids []string) error {
	if len(ids) != len(d.Slides) {
		return fmt.Errorf("pass every slide ID once (%d slides)", len(d.Slides))
	}
	next := make([]Slide, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		i := d.Index(id)
		if i < 0 || seen[id] {
			return fmt.Errorf("slide %q is unknown or repeated", id)
		}
		seen[id] = true
		next = append(next, d.Slides[i])
	}
	d.Slides = next
	return nil
}

// SetPlaceholder sets the text of a slide's placeholder, adding it when the
// slide has none of that name.
func (s *Slide) SetPlaceholder(name, text string) {
	text = strings.Trim(text, "\n")
	for i := range s.Elements {
		if s.Elements[i].Placeholder == name {
			s.Elements[i].Text = text
			return
		}
	}
	s.Elements = append(s.Elements, Element{ID: name, Type: ElementText, Placeholder: name, Text: text})
}

// SetSize changes the slide size, scaling horizontal positions of masters and
// slide elements so layouts keep their proportions.
func (d *Deck) SetSize(size string) {
	if size != Size4x3 {
		size = Size16x9
	}
	if size == d.Settings.Size {
		return
	}
	from, _ := Dimensions(d.Settings.Size)
	to, _ := Dimensions(size)
	scale := func(elements []Element) {
		for i := range elements {
			elements[i].X *= to / from
			elements[i].W *= to / from
		}
	}
	for name, master := range d.Settings.Masters {
		master.Elements = slices.Clone(master.Elements)
		scale(master.Elements)
		d.Settings.Masters[name] = master
	}
	for i := range d.Slides {
		scale(d.Slides[i].Elements)
	}
	d.Settings.Size = size
}

func cloneSlide(s Slide) Slide {
	out := s
	if s.BackgroundFill != nil {
		bg := *s.BackgroundFill
		bg.Stops = slices.Clone(s.BackgroundFill.Stops)
		if s.BackgroundFill.Scrim != nil {
			sc := *s.BackgroundFill.Scrim
			bg.Scrim = &sc
		}
		out.BackgroundFill = &bg
	}
	out.Slots = cloneMap(s.Slots)
	out.Extra = cloneMap(s.Extra)
	out.Elements = make([]Element, len(s.Elements))
	for i, el := range s.Elements {
		if el.Style != nil {
			style := *el.Style
			style.Extra = cloneMap(el.Style.Extra)
			el.Style = &style
		}
		if el.Chart != nil {
			chart := *el.Chart
			chart.Labels = slices.Clone(chart.Labels)
			chart.Series = slices.Clone(chart.Series)
			for j := range chart.Series {
				chart.Series[j].Values = slices.Clone(chart.Series[j].Values)
			}
			el.Chart = &chart
		}
		if el.Table != nil {
			table := make([][]string, len(el.Table))
			for j, row := range el.Table {
				table[j] = slices.Clone(row)
			}
			el.Table = table
		}
		el.Extra = cloneMap(el.Extra)
		out.Elements[i] = el
	}
	if s.Transition != nil {
		t := *s.Transition
		out.Transition = &t
	}
	return out
}
