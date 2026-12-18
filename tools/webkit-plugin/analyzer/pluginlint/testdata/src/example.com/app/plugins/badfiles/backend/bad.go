package backend

import (
	"os"
	"path/filepath"
)

func Files(name string, data []byte) {
	_ = os.WriteFile("/etc/passwd", data, 0o600)                     // want `os.WriteFile outside the temp dir is forbidden`
	_, _ = os.Create(name)                                           // want `os.Create outside the temp dir is forbidden`
	_, _ = os.ReadFile("/proc/self/environ")                         // want `os.ReadFile outside the temp dir is forbidden`
	_, _ = os.Open("/var/run/secrets/token")                         // want `os.Open outside the temp dir is forbidden`
	_ = os.RemoveAll("/")                                            // want `os.RemoveAll outside the temp dir is forbidden`
	_ = os.MkdirAll(filepath.Join("/srv", name), 0o700)              // want `os.MkdirAll outside the temp dir is forbidden`
	_, _ = os.MkdirTemp("/srv", "x")                                 // want `os.MkdirTemp outside the temp dir is forbidden` `\[workspace/prefer-deps-workspace\]`
	dir, _ := os.MkdirTemp("", "x")                                  // want `\[workspace/prefer-deps-workspace\]`
	_ = os.WriteFile(filepath.Join(dir, "../../etc/x"), data, 0o600) // want `os.WriteFile outside the temp dir is forbidden`
	_ = os.WriteFile(filepath.Join(dir, "ok"), data, 0o600)
}

func Links(name string, data []byte) {
	dir, _ := os.MkdirTemp("", "x")                                  // want `\[workspace/prefer-deps-workspace\]`
	_ = os.Rename(filepath.Join(dir, "a"), "/etc/cron.d/x")          // want `os.Rename outside the temp dir is forbidden`
	_ = os.Rename("/etc/shadow", filepath.Join(dir, "a"))            // want `os.Rename outside the temp dir is forbidden`
	_ = os.Symlink("/proc/self/environ", filepath.Join(dir, "env"))  // want `os.Symlink outside the temp dir is forbidden`
	_ = os.Symlink(filepath.Join(dir, "a"), "/srv/www/link")         // want `os.Symlink outside the temp dir is forbidden`
	_ = os.Link("/var/run/secrets/token", filepath.Join(dir, "tok")) // want `os.Link outside the temp dir is forbidden`
	_ = os.Chmod("/srv/app", 0o777)                                  // want `os.Chmod outside the temp dir is forbidden`
	_ = os.Chown("/srv/app", 0, 0)                                   // want `os.Chown outside the temp dir is forbidden`
	_ = os.WriteFile(filepath.Join(dir, name), data, 0o600)          // want `os.WriteFile outside the temp dir is forbidden`
	_, _ = os.Open(filepath.Join(os.TempDir(), name))                // want `os.Open outside the temp dir is forbidden`
	_, _ = os.OpenFile(dir+"/"+name, os.O_RDONLY, 0)                 // want `os.OpenFile outside the temp dir is forbidden`
	p := filepath.Join(dir, name)
	_, _ = os.ReadFile(p) // want `os.ReadFile outside the temp dir is forbidden`
}
