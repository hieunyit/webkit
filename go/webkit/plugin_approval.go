package webkit

import (
	"crypto/sha256"
	"encoding/hex"
	"runtime/debug"

	"github.com/hieunyit/webkit/go/internal/plugins"
)

// PluginGitApprovals installs the committed plugins.capabilities.json (R1, plugin-contract §R.5). `webkit-plugin sync`
// emits the call in cmd/server/plugins_gen.go with the file's content. A plugin in approval_mode git (the default in
// process) whose compiled manifest equals its committed entry is approved at startup by the deploy: no
// pending_approval, audit plugin.capabilities_approved with approved_by "deploy", the file's sha256 and the build
// commit. The file is CODEOWNERS-owned, so the review of the pull request is the approval. A file that does not parse
// stops Build.
func (a *App) PluginGitApprovals(capabilitiesJSON string) *App {
	sum := sha256.Sum256([]byte(capabilitiesJSON))
	commit := ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				commit = s.Value
			}
		}
	}
	g, err := plugins.ParseGitApprovals(hex.EncodeToString(sum[:]), commit, []byte(capabilitiesJSON))
	if err != nil {
		a.gitApprovalsErr = err
		return a
	}
	a.pm().SetGitApprovals(g)
	return a
}
