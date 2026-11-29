package project

import (
	"slices"
	"strconv"
)

// Colors are the values of Project.Color, in the order the app offers them: the colours of a project's tile, none of
// them near the red, green and amber of a thread's state.
var Colors = []string{"teal", "cyan", "sky", "blue", "indigo", "violet", "purple", "magenta", "steel", "silver"}

// TileColor is the project's colour: one of Colors, or a hue in whole degrees from 0 to 359, a colour of the owner's
// own at the brightness of the others. It is "" when the config holds neither.
func (p Project) TileColor() string {
	if slices.Contains(Colors, p.Color) {
		return p.Color
	}
	if hue, err := strconv.Atoi(p.Color); err == nil && hue >= 0 && hue < 360 {
		return strconv.Itoa(hue)
	}
	return ""
}

// FreeColor is a colour that no project of the config but the one at index self uses, other than avoid, picked by
// pick from those, or from every colour but avoid when none is left. pick returns a number from 0 to n-1.
func (c Config) FreeColor(self int, avoid string, pick func(n int) int) string {
	used := map[string]bool{avoid: true}
	for i, p := range c.Projects {
		if i != self {
			used[p.Color] = true
		}
	}
	free := slices.DeleteFunc(slices.Clone(Colors), func(color string) bool { return used[color] })
	if len(free) == 0 {
		free = slices.DeleteFunc(slices.Clone(Colors), func(color string) bool { return color == avoid })
	}
	return free[pick(len(free))]
}

// AssignColors gives each project whose folder is on this Mac and that has no colour one that no other project uses,
// and says whether it gave any. A project of another Mac keeps its entry as it is.
func (c *Config) AssignColors(pick func(n int) int) bool {
	gave := false
	for i, p := range c.Projects {
		if p.TileColor() != "" || !p.Present() {
			continue
		}
		if !gave {
			c.Projects = slices.Clone(c.Projects)
			gave = true
		}
		c.Projects[i].Color = c.FreeColor(i, "", pick)
	}
	return gave
}
