# Implementation workflow

Use this workflow for `implement` and `implement-spec`.

1. Start implementation only when the owner explicitly requests it and supplies an Issue number. Otherwise, ask for both.
2. Read the Issue and its relevant context. If a substantial new decision is needed, ask the owner before proceeding with the affected work.
3. Create a separate branch from `main`. Include the relevant Issue number in every commit message.
4. Implement the authorized scope and run appropriate checks. Commit the changes before review.
5. Review the committed changes against `main`. Fix confirmed findings, commit the fixes, and review the affected changes again. Repeat until confirmed findings are resolved.
6. After review confirms the changes, update the Issue's acceptance checkboxes using verified evidence. Leave unverified criteria unchecked, and recheck them when their required evidence becomes available.
7. For `implement`, open one pull request per Issue. For `implement-spec`, open one pull request for the entire specification.
8. Write the pull request description using the `pr` skill. Include the changes, evidence, merge danger, and review findings and their resolution.
9. Return the pull request to the owner for review. Follow the merge approval rule in `AGENTS.md`.
10. After confirming the pull request was merged, close any related Issues that remain open. Remove branches and worktrees created for the work after confirming they contain no unmerged work.
