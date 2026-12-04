package discover

import (
	"context"
	"fmt"
	"strings"

	"github.com/martindekov/drover/internal/gh"
)

// CancelledTagPrefix starts the name of the tag "drover cancel" puts on the
// origin commit of a chain it cancelled: drover-cancelled/<chain>. The tag is
// how a cancel is remembered in GitHub, even for a chain that never opened a
// PR, so Drover stays stateless.
const CancelledTagPrefix = "drover-cancelled/"

// readCancelled collects the chain IDs cancelled in the enrolled repositories.
func readCancelled(ctx context.Context, client gh.Client, observed *Observed) error {
	observed.Cancelled = map[string]bool{}
	for _, name := range observed.RepoNames() {
		if observed.Repos[name].Release == nil {
			continue
		}
		tags, err := client.ListTags(ctx, name, CancelledTagPrefix)
		if err != nil {
			return fmt.Errorf("list cancelled chains of %s: %w", name, err)
		}
		for _, tag := range tags {
			observed.Cancelled[strings.TrimPrefix(tag, CancelledTagPrefix)] = true
		}
	}
	return nil
}
