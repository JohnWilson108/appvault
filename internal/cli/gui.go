package cli

import "github.com/JohnWilson108/appvault/internal/gui"

func runGUI(args []string) error {
	fs := newFlagSet("gui", "Open the AppVault window in your browser.")
	vaultDir := fs.String("vault", "", "vault directory")
	port := fs.Int("port", 0, "listen port (0 picks a free one)")
	noOpen := fs.Bool("no-open", false, "do not open the browser")
	if _, err := parse(fs, args, "no-open"); err != nil {
		return err
	}
	return gui.Serve(gui.Options{VaultDir: *vaultDir, Port: *port, Open: !*noOpen})
}
