# Vision, mission and principles

## Mission

Make AI-written code changes trustworthy enough to review quickly: every
change arrives with evidence that anyone can verify on their own machine,
without trusting the agent, the model vendor, or NonnoFactory itself.

## Vision

A world where "an agent wrote this" is no longer a reason to distrust a pull
request, because the pull request carries a portable, signed record of what
was changed, from which exact revision, under which policy, and which
independent checks failed before and passed after.

Agents and models will keep changing. The workflow, the history and the proof
stay with the maintainer.

## The promise

> Turn an issue into a review-ready change with evidence you can verify yourself.

## Who it is for, first

A maintainer or small team with a local repository, an existing test suite,
and a coding agent they already use. They do not need another agent. They
need a reason to believe the agent's output.

## Principles

1. **Evidence over claims.** Nothing is "verified" because a model said so.
   A status is earned by a real check that ran on an exact, immutable
   candidate. Fixture data is always labelled as fixture data.
2. **Verification lives outside the worker.** The process that writes the
   change never grades it. The verifier gets a frozen snapshot, a trusted
   command profile and the expected set of checks.
3. **Untrusted by default.** Repository contents, issue text, test output
   and model responses are inputs. Authority comes only from trusted policy,
   and is enforced outside the model.
4. **Local first.** The first success happens in a terminal, with no account
   and no API key. Services are added only when a team needs them.
5. **Portable proof.** The evidence bundle is an open, versioned format.
   It can be verified offline, by a different tool, on a different CI.
6. **Agent-neutral.** Adapters are replaceable behind one typed contract.
   NonnoFactory is also reachable from any agent through MCP.
7. **Honest reporting.** Failed, skipped, blocked and never-run are distinct
   and reported as such. Benchmarks are published with raw data, including
   losses.
8. **Small, reversible steps.** Thin vertical slices, each with executable
   acceptance. Scope grows only after a pilot shows the need.

## What we are not building (yet)

- A new coding agent or model.
- A multi-tenant SaaS. v1 is a supported self-hosted install for one
  organisation.
- Autonomous merge or deploy. Humans approve; existing branch protection
  and CI/CD stay in charge.
- Memory, simulation, marketplaces. Each enters only with evidence of user
  need (see [ROADMAP](ROADMAP.md)).

## How we measure success

**North-star metric: repositories that produce at least one verified change
per week.**

Supporting metrics: activation in the first session, a second successful run
within 14 days, real merges after review, cost per accepted change, and
active external contributors.

No performance claim is made until results under the
[benchmark protocol](BENCHMARK.md) are published with raw data.
