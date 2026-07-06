//go:build windows

// Command pbsbackup-tray is the user-session system-tray client. It reflects
// service status in the tray icon/tooltip and offers quick actions (open
// dashboard, run a job, pause/resume). All state lives in the service; the tray
// is a thin client that polls the local API.
package main

import (
	_ "embed"
	"fmt"
	"os/exec"
	"sync"
	"time"

	"fyne.io/systray"

	"pbsbackup/internal/client"
)

//go:embed icon.ico
var iconData []byte

// maxJobSlots caps how many jobs appear in the "Run backup" submenu. systray
// menu items can't be removed once created, so we pre-create hidden slots and
// relabel/show them as the job list changes.
const maxJobSlots = 20

var (
	cl *client.Client

	mOpen, mRunParent, mPause *systray.MenuItem
	jobItems                  []*systray.MenuItem
	jobIDs                    []string

	mu         sync.Mutex
	lastPaused bool
)

func main() {
	systray.Run(onReady, func() {})
}

func onReady() {
	systray.SetIcon(iconData)
	systray.SetTitle("PBS Backup")
	systray.SetTooltip("PBS Backup — starting…")

	mOpen = systray.AddMenuItem("Open Dashboard", "Open the backup dashboard in your browser")
	mRunParent = systray.AddMenuItem("Run backup", "Run a job now")
	mRunParent.Disable()
	for i := 0; i < maxJobSlots; i++ {
		it := mRunParent.AddSubMenuItem("", "")
		it.Hide()
		jobItems = append(jobItems, it)
		jobIDs = append(jobIDs, "")
		idx := i
		go func() {
			for range it.ClickedCh {
				onRunClicked(idx)
			}
		}()
	}
	mPause = systray.AddMenuItem("Pause schedule", "Pause or resume scheduled backups")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("Quit", "Exit the tray app (backups keep running via the service)")

	cl, _ = client.New() // may fail if service not up yet; poll retries

	go func() {
		for range mOpen.ClickedCh {
			openDashboard()
		}
	}()
	go func() {
		for range mPause.ClickedCh {
			togglePause()
		}
	}()
	go func() {
		<-mQuit.ClickedCh
		systray.Quit()
	}()

	go pollLoop()
}

func pollLoop() {
	for {
		poll()
		time.Sleep(3 * time.Second)
	}
}

func poll() {
	if cl == nil {
		if c, err := client.New(); err == nil {
			cl = c
		} else {
			systray.SetTooltip("PBS Backup — service not reachable")
			return
		}
	}
	st, err := cl.Status()
	if err != nil {
		systray.SetTooltip("PBS Backup — service not reachable")
		mRunParent.Disable()
		return
	}

	mu.Lock()
	lastPaused = st.Paused
	mu.Unlock()

	switch {
	case st.Running && st.Current != nil:
		systray.SetTooltip(fmt.Sprintf("PBS Backup — running: %s (%d new / %d reused)",
			st.Current.JobName, st.Current.NewChunks, st.Current.ReusedChunks))
	case st.Paused:
		systray.SetTooltip("PBS Backup — schedule paused")
	default:
		systray.SetTooltip("PBS Backup — idle")
	}

	if st.Paused {
		mPause.SetTitle("Resume schedule")
	} else {
		mPause.SetTitle("Pause schedule")
	}

	updateJobs(st.Jobs)
}

func updateJobs(jobs []client.JobBrief) {
	if len(jobs) == 0 {
		mRunParent.Disable()
	} else {
		mRunParent.Enable()
	}
	for i, it := range jobItems {
		if i < len(jobs) {
			jobIDs[i] = jobs[i].ID
			title := jobs[i].Name
			if !jobs[i].Enabled {
				title += " (disabled)"
			}
			it.SetTitle(title)
			it.Show()
		} else {
			jobIDs[i] = ""
			it.Hide()
		}
	}
}

func onRunClicked(idx int) {
	if cl == nil || idx >= len(jobIDs) {
		return
	}
	id := jobIDs[idx]
	if id == "" {
		return
	}
	if err := cl.RunJob(id); err != nil {
		systray.SetTooltip("PBS Backup — " + err.Error())
	}
}

func togglePause() {
	if cl == nil {
		return
	}
	mu.Lock()
	want := !lastPaused
	mu.Unlock()
	_ = cl.SetPaused(want)
	poll()
}

func openDashboard() {
	if cl == nil {
		return
	}
	// rundll32 FileProtocolHandler opens the default browser and preserves the
	// URL fragment (#token=…) that cmd's "start" would mangle.
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", cl.DashboardURL()).Start()
}
