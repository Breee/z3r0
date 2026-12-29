package workspace

import "fmt"

// teamProviderKeysRefusal is the error when the team config carries
// provider_keys (#430, #404). zero does not move the line for you: a command
// that runs on this machine must not be taken from a team file. The error
// gives the steps to move it by hand.
func teamProviderKeysRefusal(team, local string) error {
	return fmt.Errorf(`%s: provider_keys runs a command on this machine, so it is kept in %s, never in the team config.
zero does not move it for you (#430). Move it by hand:
  1. Put the provider_keys block into %s (create the file if it is missing; it is yours, not the team's), for example:
       provider_keys:
         openai: pass show OPENAI_API_KEY
         mine: pass show MY_ENDPOINT_KEY
     The names are providers (openai, anthropic, openrouter) or endpoint names from endpoints: in the team file. The endpoints: list stays in the team file.
  2. Delete the provider_keys block from %s.
  3. Run: zero config list --global   (it prints provider_keys.<name> set, with no error).`,
		team, local, local, team)
}
