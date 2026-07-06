//go:build windows

// Command pbsbackup-service is the Windows service that schedules and runs PBS
// backups and hosts the local dashboard. It also provides install/uninstall
// and console (debug) subcommands used by the installer and during development.
package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/debug"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName    = "PBSBackup"
	serviceDisplay = "PBS Backup Service"
	serviceDesc    = "Runs scheduled Proxmox Backup Server backups and hosts the local management dashboard."
)

func main() {
	if len(os.Args) > 1 {
		switch strings.ToLower(strings.TrimLeft(os.Args[1], "-/")) {
		case "install":
			exit(installService())
		case "uninstall", "remove":
			exit(removeService())
		case "start":
			exit(startService())
		case "stop":
			exit(controlService(svc.Stop))
		case "debug", "console", "run":
			runConsole()
			return
		case "help", "?":
			usage()
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
			usage()
			os.Exit(2)
		}
		return
	}

	isService, err := svc.IsWindowsService()
	if err != nil {
		log.Fatalf("cannot determine session type: %v", err)
	}
	if !isService {
		// Launched interactively with no command: run in the foreground so a
		// developer sees logs. Use "install" to register the real service.
		runConsole()
		return
	}
	runService()
}

// pbsService adapts application to the Windows service control protocol.
type pbsService struct {
	elog debug.Log
}

func (m *pbsService) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	logf := func(f string, a ...any) { _ = m.elog.Info(1, fmt.Sprintf(f, a...)) }
	app, err := newApplication(logf)
	if err != nil {
		_ = m.elog.Error(1, "startup failed: "+err.Error())
		return false, 1
	}
	if err := app.start(); err != nil {
		_ = m.elog.Error(1, "start failed: "+err.Error())
		return false, 1
	}

	changes <- svc.Status{State: svc.Running, Accepts: accepted}
	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			app.stop()
			changes <- svc.Status{State: svc.Stopped}
			return false, 0
		default:
			_ = m.elog.Warning(1, fmt.Sprintf("unexpected control request #%d", c.Cmd))
		}
	}
	return false, 0
}

func runService() {
	elog, err := eventlog.Open(serviceName)
	if err != nil {
		return
	}
	defer elog.Close()
	_ = elog.Info(1, "starting "+serviceName)
	if err := svc.Run(serviceName, &pbsService{elog: elog}); err != nil {
		_ = elog.Error(1, "service failed: "+err.Error())
		return
	}
	_ = elog.Info(1, serviceName+" stopped")
}

func runConsole() {
	log.SetFlags(log.LstdFlags)
	logf := func(f string, a ...any) { log.Printf(f, a...) }
	app, err := newApplication(logf)
	if err != nil {
		log.Fatalf("startup failed: %v", err)
	}
	if err := app.start(); err != nil {
		log.Fatalf("start failed: %v", err)
	}
	log.Printf("running in console mode; press Ctrl+C to stop")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	log.Printf("shutting down...")
	app.stop()
}

func installService() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager (run as admin?): %w", err)
	}
	defer m.Disconnect()

	if s, err := m.OpenService(serviceName); err == nil {
		s.Close()
		return fmt.Errorf("service %s is already installed", serviceName)
	}
	s, err := m.CreateService(serviceName, exe, mgr.Config{
		DisplayName:  serviceDisplay,
		Description:  serviceDesc,
		StartType:    mgr.StartAutomatic,
		ErrorControl: mgr.ErrorNormal,
	})
	if err != nil {
		return err
	}
	defer s.Close()

	// Register an Event Log source so logf output is visible in Event Viewer.
	if err := eventlog.InstallAsEventCreate(serviceName, eventlog.Error|eventlog.Warning|eventlog.Info); err != nil {
		// Non-fatal: the service still runs, just without a named log source.
		fmt.Fprintf(os.Stderr, "warning: could not register event log source: %v\n", err)
	}
	fmt.Printf("installed service %q (auto-start)\n", serviceName)
	return nil
}

func removeService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("service %s is not installed", serviceName)
	}
	defer s.Close()
	// Best-effort stop before delete.
	_, _ = s.Control(svc.Stop)
	time.Sleep(500 * time.Millisecond)
	if err := s.Delete(); err != nil {
		return err
	}
	_ = eventlog.Remove(serviceName)
	fmt.Printf("removed service %q\n", serviceName)
	return nil
}

func startService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("service %s is not installed", serviceName)
	}
	defer s.Close()
	if err := s.Start(); err != nil {
		return err
	}
	fmt.Printf("started %q\n", serviceName)
	return nil
}

func controlService(cmd svc.Cmd) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("service %s is not installed", serviceName)
	}
	defer s.Close()
	status, err := s.Control(cmd)
	if err != nil {
		return err
	}
	fmt.Printf("sent control to %q (state %d)\n", serviceName, status.State)
	return nil
}

func usage() {
	fmt.Printf(`PBS Backup Service

Usage: %s [command]

Commands:
  install     Register the Windows service (auto-start). Run as Administrator.
  uninstall   Stop and remove the Windows service.
  start       Start the installed service.
  stop        Stop the installed service.
  debug       Run in the foreground with logs (development).
  (no args)   Run as a service when launched by the SCM, else run in foreground.
`, "pbsbackup-service.exe")
}

func exit(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
