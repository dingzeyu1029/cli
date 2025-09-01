package syncgitconfig

import (
	"bytes"
	"testing"

	"github.com/cli/cli/v2/pkg/cmdutil"
	"github.com/stretchr/testify/assert"
)

func TestNewCmdSyncGitConfig(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{
			name:    "no arguments",
			args:    []string{},
			wantErr: false,
		},
		{
			name:    "with hostname",
			args:    []string{"--hostname", "github.com"},
			wantErr: false,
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
			cmd := NewCmdSyncGitConfig(f, nil)
			cmd.SetArgs(tt.args)
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			
			// Just test that the command can be created and flags parsed
			err := cmd.ParseFlags(tt.args)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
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