package cmd

import "testing"

func TestRootNoProxyFlag(t *testing.T) {
	flag := rootCmd.PersistentFlags().Lookup("noproxy")
	if flag == nil {
		t.Fatal("--noproxy is not a persistent root flag")
	}
	if flag.DefValue != "false" {
		t.Errorf("--noproxy default = %q, want false so proxy variables are honored by default", flag.DefValue)
	}
}
