package maiao

import (
	"github.com/runetes/maiao/pkg/httptransport"
	"github.com/runetes/maiao/pkg/sshtransport"
)

// go-git does not wait for a server which has reported a push successful, so
// that a forge may kill the work recording that push: over SSH when go-git hangs
// up, over HTTP when maiao exits. See pkg/sshtransport and pkg/httptransport.
func init() {
	sshtransport.Install()
	httptransport.Install()
}
