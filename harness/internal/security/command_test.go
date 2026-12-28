package security

import "testing"

func TestCheckCommand(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		ok   bool
	}{
		{"install", []string{"npm", "install"}, true},
		{"script file", []string{"bash", "scripts/build.sh"}, true},
		{"powershell file", []string{"powershell", "-File", "build.ps1"}, true},
		{"delete build output", []string{"rm", "-rf", "dist"}, true},
		{"empty", nil, false},
		{"blank program", []string{" "}, false},
		{"shell string", []string{"bash", "-c", "npm install"}, false},
		{"combined flags", []string{"/bin/sh", "-ec", "ls"}, false},
		{"windows shell path", []string{`C:\Windows\System32\cmd.exe`, "/C", "dir"}, false},
		{"powershell command", []string{"powershell.exe", "-Command", "ls"}, false},
		{"powershell bare", []string{"pwsh", "ls"}, false},
		{"operator", []string{"npm", "install", "&&", "npm", "test"}, false},
		{"delete workspace", []string{"rm", "-rf", "."}, false},
		{"delete parent", []string{"rm", "-r", "src/../.."}, false},
		{"delete root", []string{"rm", "--recursive", "/"}, false},
		{"delete home", []string{"rm", "-fr", "~/code"}, false},
		{"delete drive", []string{"rm", "-rf", `C:\code`}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := CheckCommand(tt.argv); (err == nil) != tt.ok {
				t.Errorf("CheckCommand(%q) = %v, want ok %t", tt.argv, err, tt.ok)
			}
		})
	}
}
