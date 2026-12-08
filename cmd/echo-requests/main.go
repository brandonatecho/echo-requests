// Command echo-requests asks Echo to add the libraries it does not cover yet.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	echorequests "github.com/brandonatecho/echo-requests"
	"github.com/brandonatecho/echo-requests/check"
	"github.com/brandonatecho/echo-requests/echoreq"
	"github.com/brandonatecho/echo-requests/internal/guides"
	"github.com/brandonatecho/echo-requests/internal/version"
	"github.com/brandonatecho/echo-requests/manifest"
	"github.com/brandonatecho/echo-requests/resolve"
	"github.com/brandonatecho/echo-requests/update"
	"github.com/brandonatecho/echo-requests/web"
)

const usage = `echo-requests — check a project's dependencies against Echo, and request the ones Echo does not have.

Usage:
  echo-requests plan   [--json] [--fail-on-missing] [--no-registry-check] FILE... [--values LIST]...   check; files nothing
  echo-requests submit [--json] [--fail-on-missing] [--no-registry-check] FILE... [--values LIST]...   check, then request what is missing
  echo-requests serve  [--addr 127.0.0.1:8090] [--no-registry-check] [--no-update-check]                                   web page: upload files, see the answer, request
  echo-requests list   [--json]                                                  library values already requested
  echo-requests status [--json] REQUEST_ID                                       progress of a request submit filed
  echo-requests docs [GUIDE]                                                     list the built-in guides, or print one
  echo-requests version

FILE is a manifest or lockfile (` + manifest.Supported + `),
or a CycloneDX JSON SBOM. --values takes a plain list, one source/name=version per line
(npm/axios=1.6.7, maven/org.apache.logging.log4j:log4j-core=2.17.1, pypi/requests for the latest;
"-" reads standard input).

A dependency the file pins is checked at that version. One it does not pin (no version, or a range
such as ^1.2 or >=2) is checked at the latest version on its public registry. Each one gets an
answer: Echo has it (patched or plain), under review, blocked, missing, not on a public registry, or could not
be checked. Only missing ones are requested, only if the public registry publishes that exact version (Echo builds
public packages only), and only if they are not already requested.

Environment:
  ECHO_KEY_NAME, ECHO_KEY   Echo Images & Platform access key (Settings → Keys). Its role needs
                            repositories.read to check, image_requests.read and image_requests.write
                            to request
  ECHO_API                  API base URL (default https://api.echohq.com)
  ECHO_REQUESTS_NO_UPDATE_CHECK   set to anything to stop the page looking for a newer release (same as --no-update-check)
`

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var err error
	switch os.Args[1] {
	case "plan":
		err = cmdRun(ctx, os.Args[2:], false)
	case "submit":
		err = cmdRun(ctx, os.Args[2:], true)
	case "serve":
		err = cmdServe(ctx, os.Args[2:])
	case "docs":
		err = cmdDocs(os.Args[2:])
	case "list":
		err = cmdList(ctx, os.Args[2:])
	case "status":
		err = cmdStatus(ctx, os.Args[2:])
	case "version", "--version":
		fmt.Printf("echo-requests %s (%s, %s)\n", version.Version, version.Commit, version.Date)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func newClient() (*echoreq.Client, error) {
	name, key := os.Getenv("ECHO_KEY_NAME"), os.Getenv("ECHO_KEY")
	if name == "" || key == "" {
		return nil, errors.New("set ECHO_KEY_NAME and ECHO_KEY to an Echo Images & Platform access key")
	}
	c := echoreq.New(name, key)
	if api := os.Getenv("ECHO_API"); api != "" {
		c.Base = api
	}
	return c, nil
}

// parseArgs lets flags appear before, between and after positional arguments.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func encode(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cmdRun(ctx context.Context, args []string, submit bool) error {
	name := "plan"
	if submit {
		name = "submit"
	}
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	failOnMissing := fs.Bool("fail-on-missing", false, "exit 1 when Echo is missing any dependency (for CI)")
	noRegistryCheck := fs.Bool("no-registry-check", false, "do not confirm on the public registries that missing versions exist (nothing about them is sent there; private packages are then not told apart)")
	var lists multi
	fs.Var(&lists, "values", "plain list, one source/name=version (or source/name for the latest) per line; - is stdin (repeatable)")
	files, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(files) == 0 && len(lists) == 0 {
		return fmt.Errorf("%s needs a manifest (requirements.txt, package.json, ...), a CycloneDX SBOM, or --values FILE", name)
	}

	var results []*manifest.Result
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // the path is the CLI argument
		if err != nil {
			return err
		}
		r, err := manifest.Read(f, b)
		if err != nil {
			return err
		}
		results = append(results, r)
	}
	for _, f := range lists {
		var b []byte
		var err error
		if f == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else {
			b, err = os.ReadFile(f) //nolint:gosec // the path is the CLI argument
		}
		if err != nil {
			return err
		}
		r, err := manifest.ParseList(f, b)
		if err != nil {
			return err
		}
		results = append(results, r)
	}

	c, err := newClient()
	if err != nil {
		return err
	}
	reg := resolve.New()
	chk := &check.Checker{Echo: c, Latest: reg.Latest, Upstream: reg.Exists}
	if *noRegistryCheck {
		chk.Upstream = nil
	}
	rep := chk.Check(ctx, results)
	filing, err := check.Request(ctx, c, rep, submit)
	filingAs := ""
	if filing != nil && (len(filing.ToFile) > 0 || len(filing.Filed) > 0) {
		filingAs = echoreq.FilingAs(ctx, c)
	}
	if filing != nil {
		if *asJSON {
			if jerr := encode(struct {
				*check.Report
				Filing   *check.Filing `json:"filing"`
				FilingAs string        `json:"filingAs,omitempty"`
			}{rep, filing, filingAs}); jerr != nil && err == nil {
				err = jerr
			}
		} else {
			printReport(os.Stdout, rep, filing, filingAs)
		}
	}
	if err == nil && *failOnMissing && rep.Counts[check.Missing] > 0 {
		err = fmt.Errorf("%d dependencies are missing from Echo", rep.Counts[check.Missing])
	}
	return err
}

// statusText is how a status reads to a customer.
var statusText = map[check.Status]string{
	check.Patched:     "Echo has it, with a patched build",
	check.Available:   "Echo has it",
	check.UnderReview: "Echo has it, under review (not installable yet)",
	check.Restricted:  "Echo blocks this version",
	check.Missing:     "Echo does not have it",
	check.NotPublic:   "not on the public registry, so Echo can't build it",
	check.Unknown:     "could not be checked",
}

// printReport is best-effort terminal output; write errors are not actionable.
func printReport(w io.Writer, rep *check.Report, f *check.Filing, filingAs string) {
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
	p("Checked %d dependencies from %d files.\n", len(rep.Entries), len(rep.Files))
	for _, st := range []check.Status{check.Missing, check.Restricted, check.NotPublic, check.Unknown, check.UnderReview, check.Available, check.Patched} {
		if n := rep.Counts[st]; n > 0 {
			p("  %3d  %s\n", n, statusText[st])
		}
	}
	for _, st := range []check.Status{check.Missing, check.Restricted, check.NotPublic, check.Unknown, check.UnderReview} {
		var rows []check.Entry
		for _, e := range rep.Entries {
			if e.Status == st {
				rows = append(rows, e)
			}
		}
		if len(rows) == 0 {
			continue
		}
		p("\n%s (%d):\n", statusText[st], len(rows))
		for _, e := range rows {
			ver := e.Checked
			if e.VersionFrom == "latest" && ver != "" {
				ver += " (latest)"
			}
			p("  %-8s %-48s %-18s %s\n", e.Source, e.Name, ver, e.Detail)
		}
	}
	if len(rep.Warnings) > 0 {
		p("\nNot checked (%d):\n", len(rep.Warnings))
		for _, wmsg := range rep.Warnings {
			p("  - %s\n", wmsg)
		}
	}
	if f == nil {
		return
	}
	if len(f.AlreadyDetail) > 0 {
		p("\nAlready requested, left out (%d):\n", len(f.AlreadyDetail))
		for _, a := range f.AlreadyDetail {
			line := fmt.Sprintf("  %-60s request %d", a.Value, a.RequestID)
			if a.Status != "" {
				line += ": " + plainStatus(a.Status)
			}
			if a.FailureReason != "" {
				line += " (" + a.FailureReason + ")"
			}
			p("%s\n", line)
		}
	}
	if filingAs != "" && (len(f.ToFile) > 0 || len(f.Filed) > 0) {
		p("\nRequests are filed for: %s\n", filingAs)
	}
	switch {
	case f.Submitted && len(f.Filed) > 0:
		ids := make([]string, len(f.RequestIDs))
		for i, id := range f.RequestIDs {
			ids[i] = strconv.Itoa(id)
		}
		p("\nRequested from Echo (%d): %s\n  request id(s): %s   (echo-requests status ID)\n", len(f.Filed), strings.Join(f.Filed, ", "), strings.Join(ids, ", "))
	case !f.Submitted && len(f.ToFile) > 0:
		p("\nWould request from Echo (%d): %s\nNothing was filed. Run `echo-requests submit` with the same inputs to file these.\n", len(f.ToFile), strings.Join(f.ToFile, ", "))
	case len(f.AlreadyRequested) == 0 && rep.Counts[check.Missing] == 0:
		p("\nNothing to request.\n")
	}
	if len(f.Refused) > 0 {
		p("\nRefused by Echo's format check (%d):\n", len(f.Refused))
		for _, s := range f.Refused {
			p("  ! %s: %s\n", s.Value, s.Reason)
		}
	}
}

// cmdDocs lists the guides built into the binary, or prints one as Markdown.
func cmdDocs(args []string) error {
	gs, err := guides.List(echorequests.Docs)
	if err != nil {
		return err
	}
	switch len(args) {
	case 0:
		fmt.Println("Built-in guides (print one with: echo-requests docs <name>):")
		for _, g := range gs {
			fmt.Printf("  %-22s %s\n", g.Slug, g.Title)
		}
		return nil
	case 1:
		b, err := guides.Read(echorequests.Docs, strings.ToLower(args[0]))
		if err != nil {
			return fmt.Errorf("no guide named %q; run `echo-requests docs` to list them", args[0])
		}
		_, err = os.Stdout.Write(b)
		return err
	}
	return errors.New("docs takes at most one guide name")
}

func cmdServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8090", "address to listen on")
	noRegistryCheck := fs.Bool("no-registry-check", false, "do not confirm on the public registries that missing versions exist")
	noUpdateCheck := fs.Bool("no-update-check", false, "do not look for a newer release on GitHub (also: ECHO_REQUESTS_NO_UPDATE_CHECK=1)")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	reg := resolve.New()
	srv := &web.Server{Echo: c, Latest: reg.Latest, Upstream: reg.Exists}
	if *noRegistryCheck {
		srv.Upstream = nil
	}
	host, _, _ := net.SplitHostPort(*addr)
	if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
		srv.AllowedHosts = web.LoopbackHosts(*addr)
	} else {
		fmt.Fprintln(os.Stderr, "warning: listening beyond this machine. Anyone who can reach it can check packages and file requests with this access key; put authentication in front of it.")
	}
	// The page can prompt for a newer release and install it. "Restart" asks this function to shut the
	// server down cleanly and start the new binary in its place.
	restart := make(chan struct{}, 1)
	srv.Update = newUpdater(*noUpdateCheck)
	srv.Restart = func() {
		select {
		case restart <- struct{}{}:
		default:
		}
	}
	srv.Update.Start(ctx)

	hs := &http.Server{Addr: *addr, Handler: web.New(srv), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute, WriteTimeout: 10 * time.Minute, IdleTimeout: 2 * time.Minute}
	var restarting atomic.Bool
	go func() {
		select {
		case <-ctx.Done():
		case <-restart:
			restarting.Store(true)
		}
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	fmt.Fprintf(os.Stderr, "echo-requests listening on http://%s\n", *addr)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	if restarting.Load() {
		fmt.Fprintln(os.Stderr, "restarting into the updated version")
		if err := srv.Update.Restart(); err != nil {
			return fmt.Errorf("the update is installed, but the program could not restart itself (%w); start it again", err)
		}
	}
	return nil
}

// newUpdater is the self-updater for this program: releases of brandonatecho/echo-requests on GitHub.
func newUpdater(disable bool) *update.Updater {
	cfg := update.Config{Repo: "brandonatecho/echo-requests", Binary: "echo-requests", Current: version.Version,
		APIBase: os.Getenv("ECHO_REQUESTS_UPDATE_API")} // the override is for testing the updater against a fake GitHub
	if dir, err := os.UserConfigDir(); err == nil {
		cfg.StatePath = filepath.Join(dir, "echo-requests", "update.json")
	}
	if disable || os.Getenv("ECHO_REQUESTS_NO_UPDATE_CHECK") != "" {
		cfg.Disabled, cfg.DisabledReason = true, "update checks are turned off"
	}
	return update.New(cfg)
}

func cmdList(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print the items as JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	items, err := c.ListRequests(ctx)
	if err != nil {
		return err
	}
	var libs []echoreq.RequestItem
	for _, it := range items {
		if it.ArtifactType == "library" {
			libs = append(libs, it)
		}
	}
	if *asJSON {
		return encode(libs)
	}
	for _, it := range libs {
		state := "requested"
		if it.IsLive {
			state = "in the Echo Store"
		}
		fmt.Printf("%-60s request %d  %s\n", it.RequestedValue, it.RequestID, state)
	}
	fmt.Printf("%d library values requested.\n", len(libs))
	return nil
}

func cmdStatus(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print the status as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("status needs one request id (the one submit printed)")
	}
	id, err := strconv.Atoi(pos[0])
	if err != nil || id <= 0 {
		return fmt.Errorf("%q is not a request id", pos[0])
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	st, err := c.Status(ctx, id)
	if err != nil {
		return err
	}
	if *asJSON {
		return encode(st)
	}
	fmt.Printf("Request %d (%s): %s\n", st.RequestID, st.ArtifactType, plainStatus(st.Status))
	for _, it := range st.Items {
		line := fmt.Sprintf("  %-60s %s", it.RequestedValue, plainStatus(it.Status))
		if it.FailureReason != "" {
			line += ": " + it.FailureReason
		}
		fmt.Println(line)
	}
	return nil
}

func plainStatus(s string) string {
	switch s {
	case "pending":
		return "received, waiting for Echo's review"
	case "accepted":
		return "accepted, not in the Echo Store yet"
	case "completed":
		return "in the Echo Store"
	case "failed":
		return "Echo is not adding it"
	}
	return s
}
