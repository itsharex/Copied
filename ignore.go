package main

import (
	"slices"

	"copied/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var menuIgnore = svg(`<path d="M3 3l18 18"/><path d="M10.6 5.1A10.4 10.4 0 0 1 12 5c6 0 9.5 7 9.5 7a17 17 0 0 1-3 3.8M6.6 6.6A17 17 0 0 0 2.5 12S6 19 12 19a9.8 9.8 0 0 0 5.4-1.6"/><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2"/>`)

// ignoresApp reports whether what an app copies stays out of the history.
// The watcher asks from its own goroutine; the settings belong to the main
// thread.
func (a *app) ignoresApp(name string) bool {
	if name == "" {
		return false
	}
	var ignored bool
	mygo.RunOnMain(func() { ignored = slices.Contains(a.settings.IgnoredApps, name) })
	return ignored
}

// ignoreApp stops recording what an app copies. What it copied before stays.
func (a *app) ignoreApp(name string) {
	if name == "" || slices.Contains(a.settings.IgnoredApps, name) {
		return
	}
	a.settings.IgnoredApps = append(a.settings.IgnoredApps, name)
	a.saveSettings()
}

// unignoreApp records what an app copies again.
func (a *app) unignoreApp(name string) {
	a.settings.IgnoredApps = slices.DeleteFunc(a.settings.IgnoredApps, func(n string) bool { return n == name })
	if len(a.settings.IgnoredApps) == 0 {
		a.settings.IgnoredApps = nil
	}
	a.saveSettings()
}

// ignoredAppsOptions lists the apps not recorded, each with a button that
// records it again, and a menu that adds one of the apps copied from. A
// clip's context menu adds its app too.
func (a *app) ignoredAppsOptions(c *ui.Context) {
	t, tx := c.Theme(), locales.In(c.Locale())
	ui.Column(c.Key("ignored-apps")).Gap(8).Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, tx.IgnoredApps()).FontSize(13).FontWeight(550)
				ui.Text(c, tx.PasswordManagersSkipped()).FontSize(11.5).TextColor(t.TextMuted)
			})
			ui.Text(c, tx.IgnoredAppsHint()).FontSize(11.5).TextColor(t.TextMuted)
		})
		ui.Row(c).Wrap().Gap(6).Children(func() {
			for _, name := range a.settings.IgnoredApps {
				ui.Row(c.Key(name)).Height(28).PaddingStart(8).PaddingEnd(4).Gap(6).AlignItems(ui.Center).
					Radius(14).Background(t.Surface).Border(1, t.Border).Children(func() {
					a.sourceIconView(c, name, 16, t)
					ui.Text(c, name).FontSize(12).SingleLine()
					label := tx.UnignoreApp(name)
					remove := ui.ButtonBase(c.Key("unignore")).Size(20, 20).Shrink(0).Center().Radius(10).
						Cursor(ui.CursorPointer).Label(label).Description(label).
						OnClick(func() { a.unignoreApp(name) })
					if remove.Hovered() || remove.FocusVisible() {
						remove.Background(t.SurfaceHover).TextColor(t.Text)
					} else {
						remove.TextColor(t.TextMuted)
					}
					remove.Children(func() { ui.Icon(c, iconClose).FontSize(10) })
				})
			}
			a.addIgnoredApp(c)
		})
	})
}

// addIgnoredApp is a button whose menu lists the apps copied from that
// are still recorded.
func (a *app) addIgnoredApp(c *ui.Context) {
	t, tx := c.Theme(), locales.In(c.Locale())
	m := ui.MenuBase(c.Key("add-ignored-app"), &a.ignoreMenuOpen)
	add := m.Trigger.Height(28).PaddingStart(8).PaddingEnd(10).Gap(4).AlignItems(ui.Center).Radius(14).
		Cursor(ui.CursorPointer).Label(tx.AddIgnoredApp()).Border(1, t.Border)
	if add.Hovered() || add.FocusVisible() {
		add.Background(t.SurfaceHover).TextColor(t.Accent)
	} else {
		add.TextColor(t.TextMuted)
	}
	add.Children(func() {
		ui.Icon(c, iconPlus).FontSize(12)
		ui.Text(c, tx.AddIgnoredApp()).FontSize(12).SingleLine()
	})
	m.Popup(func(panel ui.Element) {
		popupSurface(c, panel).Width(trayMenuWidth).Padding(6).Margin(6, 0, 0, 0)
		since := dropdownEntrance(c, panel)
		var apps []string
		for _, name := range a.sources {
			if !slices.Contains(a.settings.IgnoredApps, name) {
				apps = append(apps, name)
			}
		}
		if len(apps) == 0 {
			ui.Text(c, tx.NoAppsToIgnore()).FontSize(12).TextColor(t.TextMuted).Padding(8, 10)
			return
		}
		ui.Scroll(c.Key("ignore-options")).MaxHeight(240).Gap(2).Children(func() {
			for i, name := range apps {
				item := m.Item().Height(34).Shrink(0).PaddingX(10).Gap(9).AlignItems(ui.Center).Radius(6).
					Cursor(ui.CursorPointer).Label(name).FocusRing(false)
				dropdownItemEntrance(c, item, since, i)
				if item.Hovered() || item.FocusVisible() || item.Highlighted() {
					item.Background(t.SurfaceHover)
				}
				item.Children(func() {
					a.sourceIconView(c, name, 18, t)
					ui.Text(c, name).FontSize(13).SingleLine().Grow(1).MinWidth(0)
				})
				if item.Clicked() {
					a.ignoreMenuOpen = false
					a.ignoreApp(name)
				}
			}
		})
	})
}
