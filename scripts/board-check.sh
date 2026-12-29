#!/usr/bin/env bash
# board-check: fail when the zero project board drifts from the repo.
# Checks: every open issue/PR in Breee/z3r0 is on the board with a Phase;
# every closed item on the board has Status = Done.
# Needs: gh (authenticated), jq.
set -euo pipefail

REPO="${BOARD_REPO:-Breee/z3r0}"
OWNER="${BOARD_OWNER:-Breee}"
NUMBER="${BOARD_NUMBER:-2}"

for tool in gh jq; do
  command -v "$tool" >/dev/null || { echo "board-check: missing tool: $tool"; exit 1; }
done

project_id=$(gh project view "$NUMBER" --owner "$OWNER" --format json | jq -r .id)

# Board items for the repo: number, state, phase, status.
items=$(gh api graphql --paginate -F pid="$project_id" -F query='
query($pid: ID!, $endCursor: String) {
  node(id: $pid) {
    ... on ProjectV2 {
      items(first: 100, after: $endCursor) {
        pageInfo { hasNextPage endCursor }
        nodes {
          content {
            ... on Issue { number state repository { nameWithOwner } }
            ... on PullRequest { number state repository { nameWithOwner } }
          }
          fieldValues(first: 20) {
            nodes {
              ... on ProjectV2ItemFieldSingleSelectValue { name field { ... on ProjectV2SingleSelectField { name } } }
            }
          }
        }
      }
    }
  }
}' | jq -s --arg repo "$REPO" '[.[].data.node.items.nodes[]
  | select(.content.repository.nameWithOwner? == $repo)
  | {num: .content.number, state: .content.state,
     phase: ([.fieldValues.nodes[] | select(.field.name? == "Phase") | .name] | first),
     status: ([.fieldValues.nodes[] | select(.field.name? == "Status") | .name] | first)}]')

# Open issues and PRs in the repo.
open_items=$(
  { gh issue list -R "$REPO" --state open --limit 1000 --json number -q '.[].number'
    gh pr list -R "$REPO" --state open --limit 1000 --json number -q '.[].number'
  } | sort -n -u
)

problems=0
report() { echo "board-check: $1"; problems=$((problems + 1)); }

for n in $open_items; do
  row=$(jq -c --argjson n "$n" '[.[] | select(.num == $n)] | first // empty' <<<"$items")
  if [ -z "$row" ]; then
    report "#$n is open but not on the board"
    continue
  fi
  phase=$(jq -r '.phase // ""' <<<"$row")
  [ -n "$phase" ] || report "#$n is open with no Phase"
done

while IFS= read -r row; do
  num=$(jq -r .num <<<"$row")
  state=$(jq -r .state <<<"$row")
  status=$(jq -r '.status // "none"' <<<"$row")
  if [ "$state" = "CLOSED" ] || [ "$state" = "MERGED" ]; then
    [ "$status" = "Done" ] || report "#$num is $state but Status is $status (want Done)"
  fi
done < <(jq -c '.[]' <<<"$items")

if [ "$problems" -gt 0 ]; then
  exit 1
fi
echo "board-check: ok ($(jq 'length' <<<"$items") items)"
