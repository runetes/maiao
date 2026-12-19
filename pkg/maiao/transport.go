package maiao

import "github.com/runetes/maiao/pkg/sshtransport"

// go-git hangs up on an SSH server as soon as it reports a push successful, which
// has a forge kill the work recording that push. See pkg/sshtransport.
func init() {
	sshtransport.Install()
}
