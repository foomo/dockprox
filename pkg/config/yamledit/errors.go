package yamledit

import (
	"github.com/pkg/errors"
)

// ErrAnchors is returned by Apply for a file that uses YAML anchors or
// aliases: editing an anchored node would change every alias of it.
var ErrAnchors = errors.New("uses YAML anchors; edit it in an editor")
