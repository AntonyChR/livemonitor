package gui

import (
	"context"
	_ "embed"
	"log/slog"

	"github.com/egoist/mygo"
)

//go:embed assets/tray.png
var trayIcon []byte

// handleWindowClose intercepts a window close. With active recordings it
// asks whether to quit or minimize to the tray; otherwise it preserves the
// configured minimize-to-tray behavior.
func (a *App) handleWindowClose(e *mygo.CloseEvent) {
	if a.quitting {
		return
	}

	if a.hasActiveRecordings() {
		e.PreventDefault()
		a.promptActiveRecordingsClose()
		return
	}

	if !a.minimizeToTray {
		return
	}

	e.PreventDefault()
	a.minimizeWindowToTray()
}

func (a *App) hasActiveRecordings() bool {
	if a.service != nil {
		return len(a.service.GetGlobalStatus(context.Background()).ActiveRecordings) > 0
	}
	return len(a.status.ActiveRecordings) > 0
}

func (a *App) promptActiveRecordingsClose() {
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  a.win,
		Type:    mygo.MessageWarning,
		Title:   "Grabaciones en curso",
		Message: "Hay grabaciones en curso.",
		Detail:  "Si cierra la aplicación, las grabaciones activas se detendrán. Puede minimizarla en la bandeja del sistema para seguir grabando.",
		Buttons: []string{
			"Cerrar",
			"Minimizar en la bandeja",
		},
		DefaultButton:      1,
		CancelButton:       1,
		DestructiveButtons: []int{0},
	})
	if err != nil {
		slog.Error("No se pudo mostrar el diálogo de cierre", "error", err)
		a.setNotice("No se pudo mostrar el diálogo de cierre: "+err.Error(), true)
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}

	switch result.Button {
	case 0:
		a.quitApp()
	case 1:
		a.minimizeWindowToTray()
	}
}

func (a *App) minimizeWindowToTray() {
	if err := a.showTray(); err != nil {
		slog.Error("No se pudo crear el icono de la bandeja del sistema", "error", err)
		a.setNotice("No se pudo minimizar a la bandeja del sistema: "+err.Error(), true)
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}

	if a.win != nil {
		a.win.Hide()
	}
	slog.Info("Ventana minimizada a la bandeja del sistema")
}

func (a *App) showTray() error {
	if a.tray != nil {
		return nil
	}

	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "livemonitor",
		Icon:    trayIcon,
		ToolTip: "LiveMonitor",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "Abrir", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.restoreWindow()
			}},
			mygo.Separator(),
			{Label: "Cerrar", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.quitApp()
			}},
		}),
	})
	if err != nil {
		return err
	}

	a.tray = tray
	return nil
}

func (a *App) restoreWindow() {
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
	slog.Info("Ventana restaurada desde la bandeja del sistema")
}

func (a *App) quitApp() {
	a.quitting = true
	slog.Info("Cierre total solicitado desde la bandeja del sistema")
	mygo.App.Quit()
}
