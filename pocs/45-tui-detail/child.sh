#!/bin/sh
# Stand-in for the agent log follow (in zero: ssh ... tail -f). Prints a line
# now and then, forever, from a child `sleep` so the whole process group
# has to be ended. Run directly: sh child.sh NAME.
set -u
n=0
printf 'agent %s: started\n' "${1:-ws}"
printf 'agent %s: a long line that only fits when wrap is on: %s\n' "${1:-ws}" \
	"lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod tempor incididunt ut labore et dolore magna aliqua END-OF-LONG"
while :; do
	n=$((n + 1))
	printf 'agent %s: step %d\n' "${1:-ws}" "$n"
	sleep 0.3
done
