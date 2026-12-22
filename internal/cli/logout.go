package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/johnforeland/proton-filter-cli/v2/pkg/auth"
)

// ---- logout ----

func runLogout(args []string) int {
	fs, common := newFlagSet("logout")
	if exit, ok := common.parse(fs, args); !ok {
		return exit
	}
	if os.Getenv("PROTON_ACCESS_TOKEN") != "" {
		fmt.Fprintln(os.Stderr, "error: logout ends a saved session; unset PROTON_ACCESS_TOKEN to use it")
		return 1
	}
	if !common.pickAccount() {
		return 1
	}
	store := common.store()
	stored, err := store.Load(common.account)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: loading the session: %v\n", err)
		return 1
	}
	if stored == nil {
		fmt.Printf("No session for account %q.\n", common.account)
		return 0
	}

	spin("Signing out…")
	access, err := rotate(store, common.account, stored.UID)
	if err == nil {
		err = auth.Revoke(d.apiBase, stored.UID, access)
	}
	stopSpinner()
	// A session Proton no longer has only needs deleting here.
	if err != nil && !errors.Is(err, auth.ErrSessionExpired) {
		fmt.Fprintf(os.Stderr, "error: still logged in to account %q: %v\n", common.account, err)
		return 1
	}
	if err := store.Delete(common.account); err != nil {
		fmt.Fprintf(os.Stderr, "error: deleting the session: %v\n", err)
		return 1
	}
	fmt.Printf("Logged out of account %q.\n", common.account)
	return 0
}
