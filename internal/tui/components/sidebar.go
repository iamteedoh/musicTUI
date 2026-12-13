package components

import "github.com/iamteedoh/musicTUI/internal/model"

type Sidebar struct {
	Items    []model.SidebarItem
	Selected int
}

func NewSidebar() Sidebar {
	return Sidebar{
		Items:    model.SidebarItems,
		Selected: 0,
	}
}

func (s *Sidebar) Up() {
	if s.Selected > 0 {
		s.Selected--
	} else {
		s.Selected = len(s.Items) - 1
	}
}

func (s *Sidebar) Down() {
	if s.Selected < len(s.Items)-1 {
		s.Selected++
	} else {
		s.Selected = 0
	}
}

func (s *Sidebar) CurrentView() model.View {
	return s.Items[s.Selected].View
}
