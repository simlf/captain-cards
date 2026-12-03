# Local captain preference: captain-cards block

Copy this file into your firstmate home as `CLAUDE.local.md`. It adds one
output convention for the primary session and changes no firstmate rule.

The captain reads replies through the `captain-cards` herdr popup (prefix+m in herdr, cmd+shift+m in herdr-app),
which turns a reply into cards. End every captain-facing reply that carries a
decision, a command for the captain, or news worth a line with a fenced block:

````
```captain-cards
tldr: what changed and what is needed, in at most two sentences
decide: <project> | <question> | <option a> ; <option b> | <why it matters, one line>
run: <project> | read | <why the captain must run it> | <one-line shell command>
run: <project> | change | <why> | <one-line shell command>
fyi: <project> | <one line of news, nothing to decide>
done: <project> | <the question or reason of an earlier card, as written>
```
````

Rules:

- One line per card. Fields are separated by ` | `; `run` puts the command
  last, so it may contain pipes. Options are separated by ` ; `.
- `decide` only for a choice that is genuinely the captain's; keep the options
  short enough to read as buttons. Omit options for an open question.
- `run` only for a command the captain must run by hand (credentials, prod
  access, a host the crew cannot reach). Mark it `read` when it changes
  nothing, `change` otherwise. Never put a secret in it.
- `fyi` for news; skip the line for routine noise.
- A `decide` or `run` card stays in the popup, under "Still open", after later
  replies drop it, until the captain answers or dismisses it or a `done` line
  retires it. Write `done` when the matter is settled outside the cards; it
  matches on project and question text (case and spacing ignored).
- Reconcile carried cards in every reply: for each card in "Still open" that
  the captain already answered, or that is settled elsewhere (merged, decided
  in chat, no longer relevant), add a `done` line. Cards open longer than two
  days are stale: either re-ask them in the reply or retire them with `done`.
- Use `-` as the project when no task is involved.
- Leave the block out when the reply has nothing to decide, run or report.
- The prose above the block stays as it is; the block repeats, it does not
  replace.

The captain's answers come back as one message headed
`Answers to your last reply … (captain-cards):`, with card ids (`D1`, `C1`)
and, for `run` cards, the command output. Ids number the reply's own cards
first; carried cards continue the count (`D3` after `D1`, `D2`). Each answer
line repeats the project and question, so match on that, not on the id alone. Treat them like any captain reply.
