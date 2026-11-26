package dns

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeUpstream(t *testing.T) {
	tests := []struct {
		name       string
		addr       string
		wantTarget string
		wantErr    bool
	}{
		{"plain IPv4", "1.1.1.1", "1.1.1.1:53", false},
		{"IPv4-mapped IPv6", "::ffff:1.1.1.1", "1.1.1.1:53", false},
		{"plain IPv6", "2606:4700:4700::1111", "[2606:4700:4700::1111]:53", false},
		{"domain rejected", "dns.google", "", true},
		{"scheme rejected", "tls://1.1.1.1", "", true},
		{"port rejected", "1.1.1.1:53", "", true},
		{"empty string rejected", "", "", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			target, err := normalizeUpstream(tc.addr)
			if tc.wantErr {
				assert.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.wantTarget, target)
			}
		})
	}
}

func TestParseUpstreams(t *testing.T) {
	// An empty string means no upstreams.
	targets, err := ParseUpstreams("")
	require.NoError(t, err)
	assert.Nil(t, targets)

	targets, err = ParseUpstreams("1.1.1.1")
	require.NoError(t, err)
	assert.Equal(t, []string{"1.1.1.1:53"}, targets)

	// Several valid IPs without spaces.
	targets, err = ParseUpstreams("1.1.1.1,8.8.8.8,2606:4700:4700::1111")
	require.NoError(t, err)
	assert.Equal(t, []string{"1.1.1.1:53", "8.8.8.8:53", "[2606:4700:4700::1111]:53"}, targets)

	// Whitespace around entries makes the whole parse fail.
	_, err = ParseUpstreams(" 1.1.1.1 , 8.8.8.8 ")
	assert.ErrorIs(t, err, ErrBootstrappingUnsupported)

	// One invalid entry makes the whole parse fail.
	_, err = ParseUpstreams("1.1.1.1,invalid.domain")
	assert.ErrorIs(t, err, ErrBootstrappingUnsupported)
}

func TestDns_SetUpstream(t *testing.T) {
	d := NewDns(nil, nil, nil)

	assert.Empty(t, d.upstreams)
	assert.False(t, d.upstreamsSet)

	err := d.SetUpstream("1.1.1.1,8.8.8.8")
	require.NoError(t, err)
	assert.Equal(t, []string{"1.1.1.1:53", "8.8.8.8:53"}, d.upstreams)
	assert.True(t, d.upstreamsSet)

	// Invalid upstreams return an error and replace the existing ones, so queries are refused.
	err = d.SetUpstream("bad.host")
	assert.Error(t, err)
	assert.Nil(t, d.upstreams)
	assert.False(t, d.upstreamsSet)

	// An empty string clears the upstreams, so queries go to the OS resolver.
	err = d.SetUpstream("")
	require.NoError(t, err)
	assert.Nil(t, d.upstreams)
	assert.True(t, d.upstreamsSet)
}
