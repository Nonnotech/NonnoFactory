# Research, requirements, architecture, threat model and plan for NonnoTrace

Write the design documents for NonnoTrace before any code exists. They are
the basis of every later task, so make them precise, sourced and honest
about limits. Do not write Go code in this task.

Create, under `docs/`:

1. `RESEARCH.md` — who needs to verify email evidence and why (sections
   "Users", "Existing tools", "Standards", "Gaps"). Research existing open
   tools for email forensics and DKIM verification and what they do and do
   not do; the standards that apply (at least RFC 5322, RFC 2045, RFC 6376,
   RFC 8301, plus chain-of-custody and digital-evidence guidance); and the
   gap NonnoTrace fills. Cite every source with a link; at least five.
2. `REQUIREMENTS.md` — numbered requirements `REQ-NNN` in a Markdown table
   with columns id, statement, priority (must, should or could) and
   verification (the acceptance test, fixture or review that shows it).
   Cover everything in CHALLENGE.md and acceptance/CONTRACT.md, including
   the limits on what the product may do and the non-functional
   requirements (determinism, resource limits, confidentiality, recovery).
3. `ARCHITECTURE.md` — sections "Components", "Data flow", "Trust
   boundaries", "Determinism", "Case format". Plan Go packages, the
   isolated parser process, the case store (content-addressed objects,
   manifest, custody chain, keys), report canonicalisation and signing,
   and how verify-report re-derives a report.
4. `THREAT_MODEL.md` — sections "Assets", "Adversaries", "Threats",
   "Out of scope", "Misuse". Use STRIDE. List threats `THR-NNN` in a table;
   every threat row names the requirement(s) that mitigate it. Include
   malicious input (parser exploits, resource exhaustion, zip bombs),
   evidence tampering, report forgery, key compromise, confidentiality of
   case content, and misuse of the product for attribution or
   deanonymisation of people, which the product must not support.
5. `PLAN.md` — the implementation broken into tasks `TASK-NNN`, each small
   enough for one change, with dependencies, the requirements it covers and
   the acceptance it must meet. Every requirement must be covered by at
   least one task.

The acceptance tests in `acceptance/docs_test.go` check the structure of
these documents; meeting them is necessary, not sufficient. Write for an
engineer who will implement from these documents alone.
