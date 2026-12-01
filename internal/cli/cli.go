package cli

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/JohnWilson108/appvault/internal/core"
)

// Version is overridden at build time:
//
//	go build -ldflags "-X github.com/JohnWilson108/appvault/internal/cli.Version=v1.0.0"
var Version = "0.1.0-dev"

// Run dispatches a command line.
func Run(args []string) error {
	core.Version = Version
	// `appvault --vault X` and a plain double-click both mean "open the app".
	if len(args) > 0 {
		switch args[0] {
		case "version", "--version", "-v":
			fmt.Printf("appvault %s\n", Version)
			return nil
		case "help", "--help", "-h":
			usage(os.Stdout)
			return nil
		}
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return runApp(args) // double-clicking the exe opens the window
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "app":
		return runApp(rest)
	case "gui", "ui", "browser":
		return runGUI(rest)
	case "mcp":
		return cmdMCP(rest)
	case "search", "find":
		return cmdSearch(rest)
	case "lint":
		return cmdLint(rest)
	case "audit":
		return cmdAudit(rest)
	case "shortcut":
		return cmdShortcut(rest)
	case "init":
		return cmdInit(rest)
	case "list", "ls":
		return cmdList(rest)
	case "doctor":
		return cmdDoctor(rest)
	case "pack":
		return cmdPack(rest)
	case "status":
		return cmdStatus(rest)
	case "diff":
		return cmdDiff(rest)
	case "restore":
		return cmdRestore(rest)
	case "verify":
		return cmdVerify(rest)
	case "new":
		return cmdNew(rest)
	case "scan":
		return cmdScan(rest)
	case "add":
		return cmdAdd(rest)
	case "export":
		return cmdExport(rest)
	case "cat":
		return cmdCat(rest)
	case "config":
		return cmdConfig(rest)
	default:
		return fmt.Errorf("unknown command %q — run `appvault help`", cmd)
	}
}

func usage(w *os.File) {
	fmt.Fprint(w, strings.TrimSpace(`
AppVault — declarative config backup for Windows apps

  appvault <command> [flags]

  gui                  open the window (also the default when run with no args)
  init [dir]           create a vault (default %USERPROFILE%\.appvault)
  scan                 find installed apps and suggest profiles
  add <id> --from <p>  add a profile for a folder or file you picked
  list                 list profiles and whether they are installed
  doctor               inspect paths, sizes and filters of every profile
  pack                 capture installed apps into a new snapshot
  status               compare the newest snapshot with this machine
  diff <snapshot>      preview what a restore would change
  restore <snapshot>   write a snapshot back (dry run unless --apply)
  verify <snapshot>    check stored files against their hashes
  cat <snap> <app/rel> print one stored file
  export <snapshot>    export to a zip or folder (--out, --folder)
  search <query>       find files and lines inside the snapshots (fd + grep)
  lint <file|->        check a configuration file offline
  audit <file|->       check it and ask the configured AI to explain it
  mcp                  serve the vault to other agents over MCP (stdio)
  shortcut             put an AppVault icon on the desktop
  new <id>             scaffold a profile from detected paths
  config               show or change saved preferences
                       (config set vault|export|scan-root|lang|theme|accent)

  <snapshot> may be an id, a unique prefix, or "latest".
  Global flag: --vault <dir> (or APPVAULT_DIR)

  Typical first run:
    appvault init
    appvault doctor
    appvault pack --note "clean install"
    appvault status
`)+"\n\n")
}

func newFlagSet(name, usage string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: appvault %s\n  %s\n", name, usage)
		fs.PrintDefaults()
	}
	return fs
}

// multiFlag collects repeatable / comma separated values.
type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }

func (m *multiFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if s := strings.TrimSpace(part); s != "" {
			*m = append(*m, s)
		}
	}
	return nil
}

// parse splits positionals from flags so that both `restore latest --apply`
// and `restore --apply latest` work. boolFlags lists the flags that take no
// value, which the standard flag package cannot tell us before parsing.
func parse(fs *flag.FlagSet, args []string, boolFlags ...string) ([]string, error) {
	isBool := map[string]bool{"help": true, "h": true}
	for _, b := range boolFlags {
		isBool[b] = true
	}
	var flagArgs, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			positional = append(positional, a)
			continue
		}
		flagArgs = append(flagArgs, a)
		name := strings.TrimLeft(a, "-")
		if idx := strings.Index(name, "="); idx >= 0 {
			continue
		}
		if isBool[name] {
			continue
		}
		if i+1 < len(args) {
			i++
			flagArgs = append(flagArgs, args[i])
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	return positional, nil
}
