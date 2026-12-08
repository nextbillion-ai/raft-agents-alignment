package raftclient

import "testing"

func TestNormalizeAvatarURL(t *testing.T) {
	cases := []struct {
		raw  string
		base string
		want string
	}{
		{
			raw:  "pixel:visor",
			base: "https://api.raft.build",
			want: "https://api.raft.build/api/avatars/pixel/dmlzb3I.svg",
		},
		{
			raw:  "pixel:astronaut",
			base: "https://api.raft.build/",
			want: "https://api.raft.build/api/avatars/pixel/YXN0cm9uYXV0.svg",
		},
		{
			raw:  "https://api.raft.build/api/avatars/pixel/dmlzb3I.svg",
			base: "https://api.raft.build",
			want: "https://api.raft.build/api/avatars/pixel/dmlzb3I.svg",
		},
		{
			raw:  "/api/avatars/custom/123.png",
			base: "https://api.raft.build",
			want: "https://api.raft.build/api/avatars/custom/123.png",
		},
		{
			raw:  "unknown:foo",
			base: "https://api.raft.build",
			want: "",
		},
		{
			raw:  "",
			base: "https://api.raft.build",
			want: "",
		},
	}

	for _, tc := range cases {
		if got := NormalizeAvatarURL(tc.raw, tc.base); got != tc.want {
			t.Errorf("NormalizeAvatarURL(%q, %q) = %q, want %q", tc.raw, tc.base, got, tc.want)
		}
	}
}
