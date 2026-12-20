---
name: "anti-bloat"
description: "Apply when writing, reviewing, refactoring, or planning code in any language or project — keeps it lean and obvious: no enterprise patterns, no horizontal or vertical slop, no abstraction that doesn't earn its place."
---

# Anti-bloat

- Elegant, lean, unbureaucratic — no enterprise or corporate bloat
- Small, focused functions over deep abstractions
- No unnecessary interfaces, factories, or indirection
- Comments only when *why* isn't obvious from the code — no `// constructor`, no doc comment that restates the signature

This is not a corporate Java shop. Every line of code must earn its place.

## What we mean by "corporate bloat"

Look up FizzBuzz Enterprise Edition. That's the enemy. Specifically:

- **No interface-for-the-sake-of-interface.** If there's only one implementation, use the concrete type. Interfaces are for when you genuinely have multiple implementations or need to mock in tests. A `NodeManager` interface wrapping a single `nodeManager` struct is waste.
- **No factory patterns, builders, or abstract anything.** `NewServer(cfg)` is fine. `ServerBuilderFactory.CreateBuilder().WithConfig(cfg).Build()` is a disease.
- **No "service" / "manager" / "handler" / "provider" naming unless it's genuinely managing lifecycle.** Name things after what they *do*, not what layer they sit on.
- **No DI containers or registries.** Pass dependencies explicitly. A function that takes what it needs is clearer than a framework that magically wires things together.

## Horizontal vs vertical slop

Two kinds of complexity cancer:

1. **Horizontal slop** — copy-paste duplication. Three handlers that each build the same JSON error response. Fix: small helper, but *only* when you have 3+ real instances, not preemptively.
2. **Vertical slop** — abstraction stacking. A config value goes through ConfigLoader → ConfigParser → ConfigValidator → ConfigTransformer → ConfigStore when a single `loadConfig()` function would do. Each layer adds indirection, types, and files for zero benefit.

The sweet spot: code that's *obvious on first read*. If someone needs to jump through 4 files to understand a request path, you've over-abstracted.

## Rituals and ceremonies

Code written because "that's how it's done", not because this program needs it — it reads as meaningful and isn't. A convention earns its place when it buys something here: a tool depends on it, a library requires it, a reader learns something true from it. Otherwise drop it.

- **A call that returns the same object every time is an import.** `const devices = useDevices()`, `Registry.getInstance()`, a service locator — import the thing itself.
- **No pass-through layers.** A function that only forwards to another, a method that only calls the same method on a field, a barrel file (`index.ts`) that only re-exports — call and import the real thing.
- **No accessors for plain fields.** `getName()`/`setName()` around a field with no rule to enforce is two functions doing nothing.
- **Names carry information or nothing.** No `use`, `I`, `Impl`, `Abstract`, `Base` affixes that only repeat a convention. An affix stays when it tells the caller something true — `use` on a function that must run inside a component's setup, `_n` on an active-low signal.
- **No scaffolding for a future that isn't here.** Empty interfaces, placeholder files, extension points nothing extends, config options nobody sets, a flag for something that ships once.
- **No defensive rituals.** No null check for what can't be null, no catch that rethrows unchanged or swallows the error, no re-validation of what your own code just produced. Validate external input once, where it enters.

## Concrete rules

- **Three similar lines > premature abstraction.** Don't DRY things that aren't actually the same concept — they just happen to look similar today.
- **No wrapper types around standard library types** unless adding real behavior. `type Config struct { m map[string]string }` with getters/setters around a map is pointless.
- **No "utils", "helpers", or "common" packages.** If a function is used in two places, put it where it makes more sense. One shared library, if the project needs one — that's it.
- **No error type hierarchy.** The language's own errors, with context added on the way up, are enough. Don't create `AppError`, `DomainError`, `InfraError`.
- **No middleware chains longer than 3 deep.** Auth → logging → handler. Done. If you need 7 middlewares, your architecture is wrong.
- **No ORMs, no query builders.** If you need SQL, write the queries.
- **No code generation** unless it's embedding files or generating something that genuinely can't be done at runtime.
- **No "clean architecture" layers.** There's no "domain", "application", "infrastructure", "presentation" layer split.
- **Colocate.** Types, helpers and tests live next to the code that uses them. Don't create a `types/` folder with 40 interfaces for API responses.
- **Don't rebuild what the platform already provides.** Use the framework's components and the standard library as intended.
- **No SDK between you and a plain API.** `fetch()` against your own endpoint beats a client library wrapped around it.
- **No god-objects either.** Small and single-purpose cuts both ways — a component with 500 lines of template is bloat too.
- **Standard library first**, external dependencies only when clearly justified — the standard router over a web framework, the standard test runner over an assertion library unless it genuinely helps readability.
- **Globals are fine** if they save bloat — but be careful: assume multithreading and guard them with the right primitive.
- **Keep `main` thin** — setup, wiring, serve. Logic lives in packages.
- **Tests are tables**: one table-driven test over the cases, not a copy-pasted test per case.

## When you're about to add complexity, ask:

1. Can I delete this and the code still works? → Delete it.
2. Would a new developer understand this without explanation? → If no, simplify.
3. Am I adding this because I *need* it or because it feels "proper"? → If the latter, stop.
4. If something is already implemented well and differs from the plan, keep the better version. Update the plan, don't downgrade the code.

## Commits

- Lowercase messages, no prefix (`feat`, `fix`, `chore`, etc.)
- Small, atomic commits — one logical change per commit
