# Portal: operator and admin guide

The portal turns Sentinel Precision into a weekly pentest service that a
non-technical staff member can operate. This page is the runbook.

Plan and rationale: [`plan-admin-portal.md`](plan-admin-portal.md).

## Roles

| Role | Surfaces |
|---|---|
| `operator` (you) | The full console, plus approval, templates, schedules, accounts |
| `admin` (staff) | `/portal` only: clients, hosts, documents, task submission, read-only reports |

Authorisation is enforced server-side. The admin role is refused on every console
endpoint except an explicit allowlist in `server/roles.go`, so a route added later
is operator-only until it is listed.

## First run

1. Set the operator password at `/setup` (token is printed on the server console).
2. Log in as `operator` and open **System → Portal accounts**, create one account
   per staff member. Minimum password length is 12.
3. **System → Portal review → Template**: check the seeded body
   (`config/prompt-templates/pentest-web-host.md`) and, optionally, pick a prompt
   model. With no model the business-context sentence is rendered deterministically.
4. Give the staff member their credentials over a safe channel.

## Weekly flow

1. Admin creates the client company, fills the profile (industry, market, scale),
   adds up to 5 hosts per month and uploads the authorization letter, NDA and SoW.
   Quota is soft: the sixth host is accepted with a warning.
2. Admin presses **Submit task** on one host. A draft is created **paused**, so the
   engine cannot start it.
3. The draft lands in **System → Portal review → Queue**. Read the prompt snapshot,
   then approve or reject. Rejections need no reason but carry one to the admin.
4. Approval resumes the task. The report appears read-only in the portal; review it
   before forwarding to the client.
5. **Weekly windows** (same page) schedule the draft per host, at most once a week
   inside the window you set. Nothing runs unattended: the draft still waits.

## Safety rails

- Host inventory is flat: no wildcard, exactly one host per task.
- The doctrine is seeded as `task_constraints` deny/allow, the highest-priority
  prompt block: read-only by default, at most two own accounts per host,
  self-reversible writes only, no paid transaction, no bulk, no SQL write.
- The prompt renderer refuses an unknown placeholder or a host outside the
  inventory, so a template edit cannot silently widen the scope.
- Circuit breaker: repeated 403/429/5xx pauses the task, retries after 15 minutes up
  to three times, then leaves it for you with the reason attached.
- **Stop all tasks** on the company page pauses every live task of that client.
- Test accounts from past runs are reused, and listed under **Test accounts found**
  so the client can delete leftovers at hand-over.

## Where things live

| Item | Location |
|---|---|
| Uploaded documents | `<keyDir>/portal-docs/<company>/`, outside the browsable workspace |
| Prompt snapshot per task | `tasks.prompt_snapshot` (operator only) |
| Approval audit | `tasks.approved_by`, `approved_at`, `rejected_reason` |
| Rendered prompt source | `prompt_templates` (immutable versions) |

## Known limits

- The circuit breaker counts HTTP status codes only when traffic capture is on;
  otherwise it relies on a wedged task and does not fire.
- Documents never block a run by design; the approval gate is the control.
- Delete a company only from the console (**Assets → Companies**), not the portal.
- PDF templating, email notification and client self-service are out of scope for
  this phase.
