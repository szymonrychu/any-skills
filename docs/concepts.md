# Concepts

**Spec.** The unit of work, `S-<n>` with a unique lowercase name (`notes-page`), a title and free labels. Its plan document is the spec itself: what, why, scope and design, authored as a tree of cards and published. A spec has a status, documents, tasks, approvals and a history.

**Documents.** Four built-in kinds per spec, plus any custom kind an agent or person names (`adr`, `runbook`, `threat-model`: 2 to 40 lowercase letters, digits, `-` or `_`, starting with a letter; `index`, `tasks`, `spec`, `specs`, `impl-plan` and `research-*` are reserved). Each kind is an append-only series of versions (1, 2, ...; the latest wins, earlier ones stay readable with `doc get --version`) and a card tree that publishes to it. `doc_put` (and `doc put`) splits the body at its Markdown headings into the kind's card tree, replacing it, and stores that tree compiled; `outline_import` (`outline import`) builds a tree from Markdown or, with `from_document`, from the latest version.

| Kind | Holds | Extra field |
|---|---|---|
| `plan` | the spec itself | none |
| `research` | findings that back the plan | `topic` |
| `impl_plan` | the implementation plan | header: goal, architecture, tech_stack, constraints, review_focus |
| `retro` | what was learned | none |
| custom | anything else the spec needs | none |

**Spec statuses.** `draft`, `review`, `approved`, `in_progress`, `done`, `archived`. Changes are guarded: a status moves only from the state it was read in.

| From | To |
|---|---|
| draft | review, archived |
| review | draft (also by a reject), approved (only through `approve`), archived |
| approved | in_progress (automatic when its first task starts, or manual), archived |
| in_progress | done, archived |
| done | in_progress, archived |

**Approvals.** `approve --verdict approve|reject` works on a spec in review and needs the approvers group (the local user has every role). One approval suffices. It records the verdict, note, person and the latest document versions it covered. A reject returns the spec to draft. `approvals` lists them.

**Decisions.** A question with 2 to 10 options and a recommended one, on a spec or a task (`decision_add`), open until `decision_decide` chooses one. A card shows a decision where its body holds a line with only `[[decision:<id>]]` (outside fenced code): `decision_add` with `card` appends that line to the card. Pages and the any-rag files replace the line with the question, options and current answer when they are produced, so the answer is always current; the stored text keeps the line, and `doc_get` and `outline_get` return it unchanged. A marker of a decision of another spec, or of none, stays plain text. A question is retired without an answer by `decision_decide` with `replaced_by` (a newer decision of the same spec, never one that is itself retired) or `withdraw`, or by `decision_add` with `replaces`; a retired decision is no longer open, takes no answer, and its marker shows the newest decision of the chain ("replaces decision 11") or, for a withdrawn one, a note that it was withdrawn.

**Tasks.** `T-<n>`, belonging to one spec, of kind `task` or `blocker` (something outside the work that must resolve first), with an optional assignee. Statuses:

| From | To |
|---|---|
| todo | in_progress, dropped |
| in_progress | review, todo, dropped |
| review | done, in_progress |
| done | todo |
| dropped | todo |

**Edges.** `part_of` links a task to a parent task of the same spec and forms the deliverable tree. `depends_on` links any spec or task to any other. An edge that would close a cycle is refused.

**Blocked** is derived and never stored: a node is blocked while a `depends_on` target is not satisfied (task done or dropped, spec done or archived). `task list --blocked` lists them and `graph` marks them.

**Progress.** Leaves are tasks without `part_of` children. A spec or a task subtree shows `done leaves / non-dropped leaves`, in `spec get` and `graph`.

**History.** Every write appends an event (`spec_created`, `doc_put`, `spec_status`, `approval`, task and edge changes) with actor and time; `history` pages through them in order.

**Tenants and access.** Every row belongs to a tenant, the isolation boundary. Locally the tenant is `default` (`--tenant` or `ANY_SKILLS_TENANT` selects another) and the local principal holds every role. Behind OIDC the tenant and roles come from token groups: `tenancy.tenants[]` grants a tenant to groups and its `access` lists the groups that are `readers`, `writers`, `approvers` and `admins` (admins hold every role). Without a `tenants` list the top-level `access` block applies to the default tenant. See the [configuration reference](reference/config.md).

**Layered config.** Defaults, then the user file, every `.any-skills/config.yaml` from `$HOME` down to the working directory, `$ANY_SKILLS_DIR`, `--config`, then `ANY_SKILLS_<KEY>` environment variables (`__` between levels, for example `ANY_SKILLS_DATABASE__URL`) and flags.
