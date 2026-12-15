package main

import (
	"copied/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	languageEnglish = "en"
	languageChinese = "zh-Hans"
)

func languageSetting(tag string) string {
	switch tag {
	case languageEnglish, languageChinese:
		return tag
	default:
		return "" // Empty or an unsupported setting follows the system.
	}
}

func (a *app) configureLanguage() {
	a.settings.Language = languageSetting(a.settings.Language)
	mygo.App.SetLocale(a.settings.Language)
	mygo.App.OnLocaleChanged(func(string) { a.updateTrayMenu() })
}

func (a *app) changeLanguage(tag string) {
	a.settings.Language = languageSetting(tag)
	mygo.App.SetLocale(a.settings.Language)
	a.saveSettings()
}

func (a *app) languageOptions(c *ui.Context) {
	tx := locales.In(c.Locale())
	settingChoices(c, "language", tx.Language(), &a.settings.Language, []settingChoice{
		{"", tx.FollowSystem()}, {languageChinese, "简体中文"}, {languageEnglish, "English"},
	}, a.changeLanguage)
}

// settingChoice is one of the values a setting can take, as the settings
// dialog names it.
type settingChoice struct{ value, label string }

// settingChoices is a row of the settings dialog: the setting's name, then
// a button for each of its values, the one chosen in the accent.
func settingChoices(c *ui.Context, key, title string, value *string, choices []settingChoice, change func(string)) {
	ui.Row(c.Key(key)).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(13).FontWeight(550).Grow(1)
		choiceButtons(c, title, value, choices, change)
	})
}

// choiceButtons is a button for each of a setting's values, the one chosen
// in the accent.
func choiceButtons(c *ui.Context, title string, value *string, choices []settingChoice, change func(string)) {
	t := c.Theme()
	ui.RadioGroup(c.Key("choices"), func() {
		for _, choice := range choices {
			v := choice.value
			button := ui.RadioBase(c.Key(v), value, v).Height(34).PaddingX(10).
				Center().Radius(6).Cursor(ui.CursorPointer).Label(choice.label).
				OnChange(func() { change(v) })
			fill, ink, border := t.Surface, t.Text, t.Border
			if *value == v {
				fill, ink, border = t.Accent.Alpha(0.12), t.Accent, t.Accent
			} else if button.Hovered() {
				fill = t.SurfaceHover
			}
			button.Background(fill).Border(1, border).TextColor(ink).Children(func() {
				ui.Text(c, choice.label).FontSize(12).SingleLine()
			})
		}
	}).Row().Gap(4).Label(title)
}

func filterLabelsFor(locale string) [8]string {
	tx := locales.In(locale)
	return [8]string{tx.All(), tx.Text(), tx.Code(), tx.Links(), tx.Colors(), tx.Images(), tx.Files(), tx.Favorites()}
}
