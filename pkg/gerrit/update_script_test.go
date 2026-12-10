package gerrit

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeGh answers like `gh api`: any field flag turns the request into a POST,
// which the contents API answers with 404. https://cli.github.com/manual/gh_api
const fakeGh = `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    -f|-F|--field|--raw-field) echo "gh: Not Found (HTTP 404)" >&2; exit 1 ;;
  esac
done
[ "$2" = "repos/GerritCodeReview/gerrit/contents/resources/com/google/gerrit/server/tools/root/hooks/commit-msg?ref=$EXPECTED_REF" ] || exit 1
printf '#!/bin/sh\n# upstream hook\n' | base64
`

func TestUpdateGerritHookScriptWritesUpstreamHook(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		ref  string
	}{
		"defaults to master":  {ref: "master"},
		"fetches a given ref": {args: []string{"abc123"}, ref: "abc123"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"scripts", "pkg/gerrit", "bin"} {
				require.NoError(t, os.MkdirAll(filepath.Join(root, dir), 0o755))
			}
			script, err := os.ReadFile("../../scripts/update-gerrit-hook.sh")
			require.NoError(t, err)
			copied := filepath.Join(root, "scripts", "update-gerrit-hook.sh")
			require.NoError(t, os.WriteFile(copied, script, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "bin", "gh"), []byte(fakeGh), 0o755))

			cmd := exec.Command("sh", append([]string{copied}, tc.args...)...)
			cmd.Env = append(os.Environ(),
				"PATH="+filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
				"EXPECTED_REF="+tc.ref)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))

			hook, err := os.ReadFile(filepath.Join(root, "pkg", "gerrit", "commit-msg.sh"))
			require.NoError(t, err)
			assert.Equal(t, "#!/bin/sh\n# upstream hook\n", string(hook))
		})
	}
}
