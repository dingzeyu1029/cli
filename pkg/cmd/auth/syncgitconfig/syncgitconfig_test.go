package syncgitconfig

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/cli/cli/v2/internal/config"
	"github.com/cli/cli/v2/internal/gh"
	"github.com/cli/cli/v2/pkg/cmdutil"
	"github.com/google/shlex"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewCmdSyncGitConfig(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr bool
		errMsg  string
	}{
		{
			name:    "no arguments",
			args:    []string{},
			wantErr: false,
		},
		{
			name:    "with valid hostname",
			args:    []string{"--hostname", "github.com"},
			wantErr: false,
		},
		{
			name:    "with invalid hostname containing colon",
			args:    []string{"--hostname", "github.com:8080"},
			wantErr: true,
			errMsg:  `error validating hostname "github.com:8080": invalid hostname`,
		},
		{
			name:    "with invalid hostname containing slash",
			args:    []string{"--hostname", "github.com/path"},
			wantErr: true,
			errMsg:  `error validating hostname "github.com/path": invalid hostname`,
		},
		{
			name:    "with empty hostname",
			args:    []string{"--hostname", ""},
			wantErr: true,
			errMsg:  `flag needs an argument: --hostname`,
		},
		{
			name:    "with local flag",
			args:    []string{"--local"},
			wantErr: false,
		},
		{
			name:    "with global flag",
			args:    []string{"--global"},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &cmdutil.Factory{}
			
			argv, err := shlex.Split(strings.Join(tt.args, " "))
			require.NoError(t, err)
			
			cmd := NewCmdSyncGitConfig(f, func(opts *SyncGitConfigOptions) error {
				return nil
			})
			
			// TODO cobra hack-around
			cmd.Flags().BoolP("help", "x", false, "")
			
			cmd.SetArgs(argv)
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			
			// Test command execution (which will run PreRunE for hostname validation)
			_, err = cmd.ExecuteC()
			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Equal(t, tt.errMsg, err.Error())
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSyncGitConfigOptions(t *testing.T) {
	// Test that options are properly initialized
	opts := &SyncGitConfigOptions{
		Global: true,
	}
	assert.True(t, opts.Global)
}

func TestValidateGitConfigValue(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{
			name:    "valid name",
			value:   "John Doe",
			wantErr: false,
		},
		{
			name:    "valid email",
			value:   "john.doe@example.com",
			wantErr: false,
		},
		{
			name:    "empty value",
			value:   "",
			wantErr: false,
		},
		{
			name:    "command injection attempt with semicolon",
			value:   "John; rm -rf /",
			wantErr: true,
		},
		{
			name:    "command injection attempt with ampersand",
			value:   "John & evil-command",
			wantErr: true,
		},
		{
			name:    "command injection attempt with pipe",
			value:   "John | evil-command",
			wantErr: true,
		},
		{
			name:    "command injection attempt with backticks",
			value:   "John`evil-command`",
			wantErr: true,
		},
		{
			name:    "command injection attempt with dollar",
			value:   "John$(evil-command)",
			wantErr: true,
		},
		{
			name:    "command injection attempt with backslash",
			value:   "John\\evil",
			wantErr: true,
		},
		{
			name:    "command injection attempt with newline",
			value:   "John\nrm -rf /",
			wantErr: true,
		},
		{
			name:    "command injection attempt with carriage return",
			value:   "John\rrm -rf /",
			wantErr: true,
		},
		{
			name:    "command injection attempt with tab",
			value:   "John\trm -rf /",
			wantErr: true,
		},
		{
			name:    "command injection attempt with null byte",
			value:   "John\x00rm -rf /",
			wantErr: true,
		},
		{
			name:    "too long value",
			value:   string(make([]byte, 300)),
			wantErr: true,
		},
		{
			name:    "invalid email format",
			value:   "invalid@email@format.com",
			wantErr: true,
		},
		{
			name:    "valid complex email",
			value:   "john.doe+test@example-domain.co.uk",
			wantErr: false,
		},
		{
			name:    "valid name with single quotes",
			value:   "John 'The Rock' Johnson",
			wantErr: false,
		},
		{
			name:    "valid name with double quotes",
			value:   "John \"The Architect\" Doe",
			wantErr: false,
		},
		{
			name:    "unicode characters in name",
			value:   "José García-Pérez",
			wantErr: false,
		},
		{
			name:    "unicode newline bypass attempt",
			value:   "John\u2028evil",  // Line separator U+2028
			wantErr: false, // Should be allowed - this is NOT dangerous for our use case
		},
		{
			name:    "unicode paragraph separator",
			value:   "John\u2029evil",  // Paragraph separator U+2029
			wantErr: false, // Should be allowed - this is NOT dangerous for our use case
		},
		{
			name:    "control character bypass attempt",
			value:   "John\x01evil",  // Start of text
			wantErr: true,
		},
		{
			name:    "form feed control character",
			value:   "John\x0Cevil",  // Form feed
			wantErr: true,
		},
		{
			name:    "vertical tab control character",
			value:   "John\x0Bevil",  // Vertical tab
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateGitConfigValue(tt.value)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// TestSyncGitConfigRun_ErrorHandling tests error conditions
func TestSyncGitConfigRun_ErrorHandling(t *testing.T) {
	tests := []struct {
		name      string
		runFunc   func() error
		wantErr   bool
		errSubstr string
	}{
		{
			name: "config error",
			runFunc: func() error {
				opts := &SyncGitConfigOptions{
					Config: func() (gh.Config, error) {
						return nil, errors.New("config error")
					},
				}
				return syncGitConfigRun(opts)
			},
			wantErr:   true,
			errSubstr: "config error",
		},
		{
			name: "http client error",
			runFunc: func() error {
				opts := &SyncGitConfigOptions{
					Config: func() (gh.Config, error) {
						return config.NewBlankConfig(), nil
					},
					HttpClient: func() (*http.Client, error) {
						return nil, errors.New("http client error")
					},
					Hostname: "github.com",
				}
				return syncGitConfigRun(opts)
			},
			wantErr:   true,
			errSubstr: "http client error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.runFunc()
			if tt.wantErr {
				require.Error(t, err)
				if tt.errSubstr != "" {
					assert.Contains(t, err.Error(), tt.errSubstr)
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
}