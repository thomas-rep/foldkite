// SPDX-License-Identifier: GPL-3.0-only

// Foldkite receives photos and files from the iPhone app over the local network
// and sends files back. Nothing passes through a server on the internet.
//
// docs/architecture.md describes how the parts fit together.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"foldkite/internal/desktop"
	"foldkite/internal/i18n"
	"foldkite/internal/identity"
	"foldkite/internal/notices"
	"foldkite/internal/phones"
	"foldkite/internal/server"
	"foldkite/internal/texts"
	"foldkite/internal/theme"
	"foldkite/internal/updates"
)

// receiveBuffer is how much a phone may send ahead of what the program has read.
// The default of 1 MB slows down Wi-Fi with long delays. This is the most Go allows.
const receiveBuffer = 4<<20 - 1

type options struct {
	folder     string // for received files, unless the user chose another one
	fixed      bool   // folder was given on the command line
	configPath string // of the identity file; other settings are kept next to it
	phonePort  int
	windowPort int
	background bool
	windowURL  string
}

func parseOptions() (options, error) {
	folder, config, err := defaultPaths()
	if err != nil {
		return options{}, err
	}
	var o options
	flag.StringVar(&o.folder, "dir", folder, "folder for received files")
	flag.StringVar(&o.configPath, "config", config, "identity file")
	flag.IntVar(&o.phonePort, "port", 53530, "port the phone connects to")
	flag.IntVar(&o.windowPort, "ui-port", 53531, "port of the local page")
	flag.BoolVar(&o.background, "no-browser", false, "start in the background without opening the window")
	flag.StringVar(&o.windowURL, "window", "", "internal: show the window for this address")
	flag.Parse()
	flag.Visit(func(f *flag.Flag) { o.fixed = o.fixed || f.Name == "dir" })
	return o, nil
}

// configFile returns the path of a file next to the identity file.
func (o options) configFile(name string) string {
	return filepath.Join(filepath.Dir(o.configPath), name)
}

func main() {
	o, err := parseOptions()
	if err != nil {
		desktop.ShowMessage(err.Error())
		os.Exit(1)
	}
	logToFile(o.configFile("foldkite.log"))
	if o.windowURL != "" { // the window is a process of its own
		desktop.RunWindow(o.windowURL, filepath.Dir(o.configPath))
		return
	}
	translator := i18n.New(o.configFile("settings.json"), desktop.Languages())
	if err := run(o, translator); err != nil {
		log.Print(err)
		desktop.ShowMessage(translator.Explain(err))
		os.Exit(1)
	}
}

func run(o options, translator *i18n.Translator) error {
	id, err := identity.Load(o.configPath)
	if errors.Is(err, identity.ErrDamaged) {
		return &i18n.Error{Key: "error.identity", Args: i18n.Args{"path": o.configPath}}
	}
	if err != nil {
		return err
	}
	id.Port = o.phonePort
	if id.Name, _ = os.Hostname(); id.Name == "" {
		id.Name = "Windows PC"
	}

	// Holding this port also keeps a second copy from starting.
	windowHost := net.JoinHostPort("127.0.0.1", strconv.Itoa(o.windowPort))
	windowListener, err := net.Listen("tcp", windowHost)
	if err != nil {
		other := runningCopy{host: windowHost, showKey: id.ShowKey()}
		if handled, err := other.takeOver(o.background); handled {
			return err
		}
		return portError(o.windowPort, err)
	}

	choice := folderChoice{o.configFile("folder.json")}
	keepFolder := choice.save
	if o.fixed { // for this run only
		choice, keepFolder = folderChoice{}, func(string) error { return nil }
	}
	received, ok, err := openFolder(o, choice, translator)
	if err != nil || !ok {
		return err
	}
	registry, err := phones.Open(o.configFile("devices.json"))
	if err != nil {
		return err
	}
	sending, err := server.OpenOutbox(received, registry)
	if err != nil {
		return err
	}
	tlsConfig, err := id.TLS()
	if err != nil {
		return err
	}
	phoneListener, err := net.Listen("tcp", fmt.Sprintf(":%d", o.phonePort))
	if err != nil {
		return portError(o.phonePort, err)
	}
	log.Printf("started, page http://%s, folder %s", windowHost, received.Root())

	shell := desktop.NewShell("http://" + windowHost + "/?k=" + id.WindowKey())
	shell.RefreshAutostart()
	checker := updates.Open(o.configFile("updates.json"), version)
	go checker.Run(context.Background())
	s := server.New(server.Options{
		Identity: id, Store: received, Phones: registry, Outbox: sending,
		Translator: translator, Shell: shell, PairedMark: o.configFile("paired"),
		KeepFolder: keepFolder, Updates: checker,
		Notices: notices.Open(o.configFile("notices.json")),
		Theme:   theme.Open(filepath.Dir(o.configPath)),
		Texts:   texts.Open(o.configFile("texts.json")),
	})
	defer s.Close()

	failed := make(chan error, 2)
	go func() {
		srv := &http.Server{Handler: s.WindowHandler(windowHost), ReadHeaderTimeout: 10 * time.Second}
		failed <- srv.Serve(windowListener)
	}()
	go func() {
		srv := &http.Server{Handler: s.PhoneHandler(), TLSConfig: tlsConfig,
			ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute,
			HTTP2: &http.HTTP2Config{MaxReceiveBufferPerConnection: receiveBuffer, MaxReceiveBufferPerStream: receiveBuffer}}
		failed <- srv.ServeTLS(phoneListener, "", "")
	}()
	if !o.background {
		if err := shell.ShowWindow(); err != nil {
			log.Printf("open window: %v", err)
		}
	}
	return desktop.Tray{
		Shell:     shell,
		Folder:    s.Folder,
		Status:    func() string { return status(translator, registry, s.Received()) },
		Text:      translator.Text,
		Working:   s.Working,
		Notice:    s.Notice,
		ShowNews:  s.ShowArrived,
		ShowError: func(err error) { desktop.ShowMessage(translator.Explain(err)) },
	}.Run(failed)
}

func portError(port int, err error) error {
	return &i18n.Error{Key: "error.port", Args: i18n.Args{"port": port}, Err: err}
}

// status is the line shown when pointing at the tray icon.
func status(t *i18n.Translator, registry *phones.Registry, received int) string {
	online := 0
	for _, p := range registry.List() {
		if p.Online {
			online++
		}
	}
	state := t.Text("tray.waiting", nil)
	if online > 0 {
		state = t.Text("tray.connected", i18n.Args{"n": online})
	}
	return t.Text("tray.received", i18n.Args{"state": state, "n": received})
}
