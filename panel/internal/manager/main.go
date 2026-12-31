package manager

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"

	"naiveproxy-panel/internal/clientconfig"
)

// Main is invoked exclusively as a local command. None of these commands
// are dynamic RPC method names or executable paths supplied by the panel.
func Main(args []string) {
	err := dispatch(args)
	if err == skip {
		os.Exit(125)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func dispatch(args []string) error {
	if len(args) == 0 {
		return invalid
	}
	op, a := args[0], args[1:]
	switch op {
	case "write-manifest":
		return writeManagedManifest(a)
	case "verify-manifest":
		return verifyManagedManifest(a)
	case "basepath":
		if len(a) == 1 {
			return basePath(a[0])
		}
	case "connection-plan":
		return connectionPlan(a)
	case "status":
		if len(a) == 3 {
			return panelStatus(a[0], a[1], a[2])
		}
	case "user-config":
		if len(a) != 9 {
			return invalid
		}
		base, err := currentBasePath(a[2])
		if err != nil {
			return err
		}
		a[2] = base
		if err := panelStatus(a[0], a[1], a[8]); err != nil {
			return err
		}
		return render(a[:8])
	case "render":
		return render(a)
	case "legacy-clients":
		if len(a) == 3 {
			return clientconfig.RenderLegacy(a[0], a[1], a[2])
		}
	case "verify-resources", "stage-resources", "stage-client-resources":
		return resources(op, a)
	case "exchange-clients":
		if len(a) == 2 {
			return unix.Renameat2(unix.AT_FDCWD, a[0], unix.AT_FDCWD, a[1], unix.RENAME_EXCHANGE)
		}
	case "clients":
		if len(a) == 5 {
			return clientconfig.RenderIncremental(a[0], a[1], a[2], a[3], a[4])
		}
		if len(a) == 3 {
			return clientconfig.Render(a[0], a[1], a[2])
		}
	case "ranges":
		if len(a) != 1 {
			return invalid
		}
		r, err := ranges(a[0])
		if err != nil {
			return err
		}
		fmt.Println(strings.Join(r, "\n"))
		return nil
	case "connection.update", "decoy.update", "acl.update":
		return settings(op, a)
	case "validate-user", "stage-user":
		c, pw, err := userRequest(os.Stdin)
		if err != nil {
			return err
		}
		if op == "validate-user" {
			fmt.Printf("%s\t%s\n", c.Operation, c.Username)
			return nil
		}
		if len(a) != 2 {
			return invalid
		}
		if err = c.stage(a[0], a[1], pw); err != nil {
			return err
		}
		if c.Operation != "users.reset-traffic" {
			if err = c.saveOptions(a[1] + ".options"); err != nil {
				return err
			}
		}
		fmt.Printf("%s\n%s\n%s\n", c.Operation, c.Username, c.NewUsername)
		return nil
	case "apply-user-options":
		if len(a) == 3 {
			return applyUserOptions(a[0], a[1], a[2])
		}
	case "move-outbound":
		if len(a) == 3 {
			return moveUserKey(a[0], "Users", a[1], a[2])
		}
	case "rename-policy":
		if len(a) == 3 {
			return renamePolicy(a[0], a[1], a[2])
		}
	case "live":
		return live(a)
	case "cli":
		if len(a) != 2 {
			return invalid
		}
		params, err := cliArgs()
		if err != nil {
			return err
		}
		return socket(a[0]).cli(a[1], params)
	case "policy":
		if len(a) != 2 {
			return invalid
		}
		value, err := policyValue(a[0], a[1])
		if err != nil {
			return err
		}
		fmt.Println(value)
		return nil
	case "diagnose":
		return diagnose(a)
	case "connect":
		if len(a) == 3 {
			return connect(a[0], a[1], a[2])
		}
	case "valid-ref":
		if len(a) == 1 && validRef(a[0]) {
			return nil
		}
	case "relation":
		if len(a) == 4 && allowed(a[0], a[1], a[2], a[3] == "1") {
			return nil
		}
	case "source":
		if len(a) != 2 {
			return invalid
		}
		ref, err := source(a[0], a[1])
		if err != nil {
			return err
		}
		fmt.Println(ref)
		return nil
	case "latest":
		if len(a) != 1 {
			return invalid
		}
		sha, err := latest(a[0])
		if err != nil {
			return err
		}
		fmt.Println(sha)
		return nil
	case "update":
		return update(a)
	case "download":
		return download(a)
	}
	return invalid
}
