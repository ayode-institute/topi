<!--
© 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
SPDX-License-Identifier: MIT

Licensed under the MIT License. See LICENSE in the repository root.
https://ayode.institute
-->

# topi contributor instructions

Read `README.md`. This is a public MIT project of generic tools.

**Generic means generic.** No client's role names, repository slugs, stack model,
schema, issue numbers or vocabulary appear here — not in code, fixtures, examples,
comments or documentation. A tool that needs such a fact takes it as a parameter
or from a configuration file. A tool whose interface would differ per client does
not belong in this repository.

Every change is measured: `make check` must be green (gofmt, go vet, the full
test suite), and a test must use no network and no credentials. A refusal is a
first-class result: name the input that was refused, never repair it silently.
