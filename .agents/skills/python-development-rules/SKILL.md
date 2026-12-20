---
name: "python-development-rules"
description: "Apply whenever writing, editing, reviewing, refactoring, debugging, or optimizing Python code, scripts, packages, or tests."
---

# Python development rules

Also you MUST load the `anti-bloat` and `beautiful-song` skills before starting — these rules assume both.

Python's strength is short, readable, dynamic code — not corporate Java wearing indentation. Target current Python 3 (3.12+). Keep it simple and obvious; skip ceremonies that don't earn their place.

## Naming and formatting

- `camelCase` for functions, methods, variables, and parameters; `PascalCase` for classes; `UPPER_SNAKE_CASE` for constants (`MAX_RETRIES`, `DEFAULT_TIMEOUT`). Initialisms keep one case where natural: `ID`, `URL`, `HTTP` — `nodeID`, `parseURL`, `httpClient`. This intentionally overrides PEP 8's `snake_case` convention — except where Python or an existing codebase requires it (dunder methods, overriding library methods, or surgical edits in an existing `snake_case` file)
- `is`/`has`/`can` prefixes for booleans and status checks: `isEmpty`, `hasData`, `canConnect`
- short names are good when the scope is visible at once and the meaning is apparent: `i`, `n`, `f`, `p`, `k`, `v`, `cfg`, `srv`, `row`; a name grows with its scope. Avoid corporate monstrosities like `FileMenuToolBarButtonPropertyDeclarationFactory`
- name things after what they *do*, not what layer they sit on — no `Service`, `Manager`, `Handler`, `Provider`, `Factory`, or `Helper` unless it genuinely manages a lifecycle
- no Hungarian notation or bureaucratic prefixes/suffixes; no leading `_` ritual on every local helper unless marking a real module-private boundary, and never double-underscore mangling (`__name`) by habit
- module and package names short, lowercase, one word, named for what they provide; never `utils`, `helpers`, `common`, `models`, `types`
- 4 spaces per indent, LF line endings, final newline, no trailing whitespace
- the happy path runs down the left edge: handle edge and error cases and return early, no `else` after a `return` or `raise`, early `continue`/`break` in loops instead of nesting
- a short one-line guard is fine when it reads cleanly (`if not items: return []`), otherwise break to the next line; never cram loops or multi-part expressions onto one line
- a function reads as steps with an empty line between them — inside blocks too. A step is whatever belongs together by meaning: initialising values, applying defaults, opening a resource and reading it, validating input. Not an empty line after every statement or block: a run of similar checks or defaults stays one step. Empty lines aren't bloat; code without them is harder to read, not shorter
- keep lines under about 100 columns. A call that fits stays on one line — decide whether it needs breaks by semantic meaning. A longer one: first name an intermediate value; if it still doesn't fit, break it into a few lines of related arguments, not one argument per line:
```python
run(repo, [
    'git',
    '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
    'commit', '-qm', 'broken build',
])
```
- a bare `True`/`False` argument that doesn't read at the call site becomes a keyword argument (`stop(force=True)`) or a small named helper (`interrupt()`)
- comments and docstrings only when *why* isn't obvious from the code — no docstring that restates the signature, no `Args:/Returns:/Raises:` Javadoc tables on obvious functions. A concise module or script docstring explaining purpose and usage is good; boilerplate everywhere is noise

Not this — ceremony, type noise, dataclass and class wrapper doing a function's job:

```python
# Bad exaple of overcomplication
from __future__ import annotations
from dataclasses import dataclass
from pathlib import Path
from typing import Optional

@dataclass(frozen=True)
class NodeRecord:
    id: str
    host: str
    port: int

class NodeConfigLoaderService:
    def __init__(self, path: Path) -> None:
        self._path: Path = path

    def load_nodes(self) -> list[NodeRecord]:
        raw: dict[str, list[dict[str, object]]] = json.loads(self._path.read_text())
        result: list[NodeRecord] = []
        for item in raw.get('nodes', []):
            result.append(NodeRecord(
                id=str(item['id']),
                host=str(item['host']),
                port=int(item.get('port', 8080)),
            ))
        return result
```

but this — plain functions, plain dicts, clear steps:

```python
DEFAULT_PORT = 8080

def loadNodes(path):
    raw = json.loads(Path(path).read_text(encoding='utf-8'))

    nodes = []
    for item in raw.get('nodes', []):
        nodes.append({
            'id': item['id'],
            'host': item['host'],
            'port': item.get('port', DEFAULT_PORT),
        })

    return nodes
```

A whole function, in steps:

```python
# writeAtomic replaces path with data; readers see the old file or the new one, never a torn write.
def writeAtomic(path, data):
    target = Path(path)
    fd, tmpPath = tempfile.mkstemp(prefix='.tmp-', dir=target.parent)

    try:
        with os.fdopen(fd, 'wb') as f:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())

        os.replace(tmpPath, target)
    except Exception:
        os.unlink(tmpPath)
        raise
```

## Language use

- **no type annotations by default.** Python is dynamic; annotating every parameter, return type, and local with `Optional[...]`, `dict[str, Any]`, `TypedDict`, `Protocol`, `TypeVar`, and `cast(...)` adds visual clutter and ceremony for no runtime value. Skip type annotations unless a framework genuinely needs them at runtime (such as FastAPI route parameters) or you are making a surgical edit inside an existing strictly-typed codebase
- **no dataclasses, OOP, or classes as rituals.** Plain functions, dicts, lists, sets, and tuples cover most programs. Don't wrap a dict in a `@dataclass`, `NamedTuple`, Pydantic model, or class just because it feels "proper". Use a class when there is genuine stateful lifecycle, several methods operating on shared state, or a real protocol/resource (`__enter__`/`__exit__`). Use `@dataclass` only when a true value object with equality/repr across many call sites genuinely earns it — never as a reflex
- **no ABCs, interfaces, factories, builders, or DI containers.** Python has duck typing and first-class functions. Pass functions, callables, or plain objects directly — no `BaseClient(ABC)`, `AbstractParser`, `ClientFactory`, `ConfigBuilder`, or magic registries
- **no getters, setters, or `@property` around plain fields.** Read and write attributes directly (`node.name`). Use `@property` only for a real computed value or invariant
- **no wrapper classes around standard library types or dicts** unless adding real behaviour
- **standard library first; external dependencies only when clearly justified.** `pathlib`, `json`, `sqlite3`, `subprocess`, `argparse`, `logging`, `urllib`/`http.client`, `csv`, `re`, `itertools`, `concurrent.futures`, `tempfile`, `shutil` before pulling in packages. Raw SQL through `sqlite3` or the DB driver over ORMs and query builders
- **build strings with f-strings**, not `+` chains or `.format()` — the template shows the output's shape at a glance
- **context managers (`with`)** for files, locks, temp resources, and connections so teardown always follows setup
- **keep comprehensions simple.** A one-line list/dict/set comprehension is great when it reads at a glance; the moment it nests or needs reading twice, write a plain `for` loop
- **exceptions:** let them propagate instead of wrapping every call. Catch specific exceptions only where you can actually recover or add real context (`raise RuntimeError(f'read {path}: {e}') from e`). Never bare `except:` and never silent `except Exception: pass` that hides real failures. No custom exception hierarchy (`AppError`, `DomainError`, `InfraError`) — built-in exceptions (`ValueError`, `RuntimeError`, `FileNotFoundError`, `OSError`) are enough; define a custom exception only when callers genuinely catch and branch on it
- **flat modules, no barrel re-export sprawl.** No `src/app/domain/services/impl/...` layer trees and no `__init__.py` files that just re-export everything — import from the module that defines it
- **a helper used in one place can be a nested function** next to its use, binding what it needs instead of taking it all as parameters
- **globals are fine** if they save bloat — module-level state or caches are often cleaner than threading a context object everywhere. If threads share mutable globals, guard them with `threading.Lock`
- **avoid Python footguns:** never use mutable default arguments (`def add(items=None):`, not `items=[]`); pass `timeout=` on network and subprocess calls; pass argv lists to `subprocess.run([...])` rather than `shell=True` unless shell syntax is genuinely needed, and check the return code (`check=True` or explicit check)
- **keep `main` thin** — parse args, wire config, call the real functions, exit with status (`if __name__ == '__main__': main()`)

## Performance

- measure before optimising (`time.perf_counter()`, `cProfile`) — don't complicate clear code without evidence
- pick the right built-in first: `set`/`dict` for membership and lookups over scanning lists; `''.join(parts)` over string `+=` in loops; stream large files line by line or with generators instead of reading everything into memory
- let C-backed standard library or native modules (`re`, `json`, `itertools`, `sqlite3`, or `numpy` for real numeric work) do bulk work instead of tight Python loops over millions of items
- bound concurrency — never spawn unbounded threads or tasks per item; use `ThreadPoolExecutor(max_workers=...)` or a semaphore
- no unbounded retry or spin loops — bound the count and complain loudly when it trips

## Tests

- `unittest` (stdlib, zero dependencies) or `pytest` when already in the project — match what's there
- table-driven tests (`for` loop with `self.subTest(...)` in `unittest`, or `@pytest.mark.parametrize` in `pytest`) over copy-pasted test methods per case
- hand-written fakes and plain dicts/functions over tangled `unittest.mock` patch stacks; `tempfile.TemporaryDirectory` or `tmp_path` instead of manual setup and cleanup
- test behaviour and failure semantics — never lexical/source-inventory tests or tests that only assert a mock was called

## Working style

- write self-documenting code. Comments where the reasoning isn't obvious, or where something that looks like a mistake must stay; history — commit ids, "proven", who decided what — belongs in git, not in the source. Always ask why you're adding something — no cargo cult
- before writing a helper, check whether the project or the standard library already has one
- keep files sensibly sized: split by what the code does instead of growing multi-thousand-line monsters, but don't fragment it into confetti either
- no security theatre and no defensive theatre: don't validate conditions that can't occur, don't re-check what your own code established, no broad `try`/`except` out of fear. Validate external input once, where it enters; trust it inside. Code that fails loudly is easier to fix than code that hides failure
- respect the code already written and match its style, even where you'd do it differently — including keeping `snake_case` or type annotations when making surgical edits to an existing codebase that already uses them
- surgical changes only: every changed line should trace to what was asked, for a reason you understand. Don't touch unrelated code for cosmetic purposes — the extra diff noise risks breaking things. Don't "improve" adjacent code, comments, or formatting as a side effect; never remove code or comments you don't fully understand; if you notice a genuine problem nearby, mention it instead of silently fixing it. Do clean up what your own change made unused, and when replacing something, replace it — don't leave the old path behind "just in case". If in doubt, confirm first
- fight over-engineering: horizontal slop (copy-paste) and vertical slop (abstraction stacked on abstraction) are both failures — the anti-bloat skill holds the full manifesto, and it applies here
- don't run with silent assumptions: when a request is ambiguous, state the interpretation you're taking; push back when a simpler approach exists
- if something is already implemented better than the plan suggests, say so and keep the better version — update the plan, don't make the code worse

## Preferred tools

Plain `python3` (current Python 3 release). Stdlib-only scripts need no virtual environment or packaging files at all. When third-party dependencies are genuinely needed, use `uv` or `venv` with a minimal `pyproject.toml` — no constellation of `setup.py`, `tox.ini`, `mypy.ini`, and `flake8` configs. Don't run formatters or checkers (`black`, `mypy`, or default PEP 8 naming lint rules) that fight the house style (`camelCase`, untyped code, intentional layout); if `ruff` is used, keep it on real bug checks, not style policing.
