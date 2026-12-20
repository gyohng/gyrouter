---
name: "cpp-development-rules"
description: "Apply whenever writing, editing, reviewing, refactoring, debugging, or optimizing C++/C, headers, CMake, JUCE, DSP, or native code."
---

# C++ development rules

Also you MUST load the `anti-bloat` and `beautiful-song` skills before starting — these rules assume both.

Formatting follows the Java-inspired style that CLion applies by default.

## Naming and formatting

- camelCase for functions and variables, PascalCase for types, SCREAMING_SNAKE_CASE for constants and enum values
- `is`/`has`/`can` prefixes for status checks: `isEmpty()`, `isAvailable()`, `hasData()`
- short names are good: `i`, `item`, even `btn` or `b` when the scope is visible at once and the meaning is apparent; avoid at all cost the likes of `getFileMenuToolBarButtonPropertyDeclarationFactory`
- no Hungarian notation or similar nonsense: no prefixes on member/private variables, no underscore suffixes, no bureaucratic naming conventions. Members get plain names too — a pimpl pointer can be just `p` or `P`, not `p_impl_`
- parameter names may shadow members — disambiguate with `this->`: `this->gain = gain;`
- opening braces on the same line; no indentation inside namespaces
- no space between a function name and its arguments; one space between `if`/`while`/`for`/`switch` and the opening parenthesis
- generally one empty line after a closing block
- no redundant braces around single-statement bodies
- label distant closing braces: `}; // class MyClass`, `} // processSamples`
- prefer `i++` over `++i` when there's no difference
- a bare `true`/`false` argument that doesn't read at the call site gets a trailing comment — `stop(true); // interrupted` — or better, a named helper next to the declaration: `void interrupt() { stop(true); }` with `stop()` defaulting to false, and callers use `interrupt()`
- `#pragma once` in headers, use this instead of the traditional C guards
- for the code headers you write, always use `.h` extension and never `.hpp`, `.hh` or any stuff like that --> always `.h` for headers. for generated files, you can use `.gen.h` or whatever other suffix before .h, but if it's a header, it ends with `.h`
- class declaration - repeat `private:` section before starting private members, even though you might have had private functions above already. Add empty lines between semantically different sections of the member definitions or definition groups, etc.
- use intelligent line breaks when reads better, for example, here:
    if (!authority.release(releaseError) && lastError.empty())
        lastError = releaseError;
  this reads better with the line break before lastError. while an early return like this reads better without line break:
    if (!validateInput(input)) return false;

- add empty lines intelligently for better readability, for example, between a block of variable declarations and the first statement that uses them, or between a block of statements and the next block of statements that are semantically different. example:

bool writeChunk(Sink &sink, const float *samples, size_t frames) {
    if (frames == 0) return true;
    if (lease.isLost())
        return fail("writer lease lost mid-write");

    if (format.compressed) {
        quantize(samples, frames, format.bits, pcm.data());

        string error;
        if (!sink.encoder->process(pcm.data(), frames, error))
            return fail(error.empty() ? "encode failed" : error);

        sink.dataBytes += (long long)frames * format.bytes;
        return true;
    }

    const auto blockBytes = (long long)frames * format.bytes;
    if (blockBytes > options.fileSizeLimit - sink.file.payloadOffset() ||
        sink.dataBytes > options.fileSizeLimit - sink.file.payloadOffset() - blockBytes)
        return fail("chunk size is unrepresentable");

    const auto nextBytes = sink.dataBytes + blockBytes;
    if (!sink.largeFile && sink.file.headerOverhead() + nextBytes > options.headerSizeLimit) {
        vector<char> header;
        string error;

        if (!buildHeader(nextBytes, format, true, sink.file, header) ||
            !storage.pwriteAll(sink.fd, header.data(), header.size(), 0, error))
            return fail(error.empty() ? "large-file header promotion failed" : error);

        sink.largeFile = true;
    }

    pack(samples, frames, format, packed.data());

    string error;
    if (!storage.writeAll(sink.fd, packed.data(), size_t(blockBytes), error))
        return fail(error.empty() ? "write failed" : error);

    sink.dataBytes = nextBytes;
    return true;
} // writeChunk

## Language use

- modern C++ — currently C++23, with the GNU extensions supported by Ubuntu 24 GCC/clang: unique_ptr, min/max from `<algorithm>`, `format` if available, containers, utilities, lambdas, string_view (`""sv` where useful), inline member initialisation, constexpr where it fits (`constexpr int BLOCKSIZE = 128;`)
- group related declarations of the same type with comma. i.e., `int a = 1, b = 2, c = 3;` instead of repeating `int`.
- but don't overindulge in modern C++ for its own sake — use C where it's genuinely better. `std::this_thread::sleep_for(std::chrono::microseconds(1000))` is extremely ugly; `usleep(1000)` is a million times better — avoid `std::chrono` in general. printf and the C file API are fine when the code comes out shorter; avoid `cout <<`, prefer `format`
- `boost` library approach is an anti-pattern
- `JUCE` runtime library (though not their GUI) is a good positive example of good practices. If JUCE is already added to the project/repo where you're developing, and there's an indication that we can use juce - then mix and match JUCE with the standard library, whichever reads better per area (`string` for structures, `clamp` over `jlimit` — some JUCE containers are slower), and keep the boundary clean — don't turn the source into JUCEzilla. do not introduce JUCE dependency unless it's already there though.
- in implementation files, prefer `using namespace` (std included) — or, when only a few names are needed, `using std::unique_ptr`-style declarations — over punctuation-heavy nested qualifiers. Exception: `std::move` always stays `std::move`
- you may add `using` directives into the headers if it makes things better, but not blanket using namespace std. but you can bring string_view, ""sv operator, unique_ptr and other non-ambiguous things even into the header, and sometimes - if there's a lot of it - even things like vector, unordered_map, etc, if it saves a lot of punctuation
- for frequently used types in implementation, do using std::string, std::vector, std::array, etc, so that you don't have to repeat std:: every time. size_t also without std:: prefix.
- plain types over stdint: char, unsigned char, short, unsigned short, int, unsigned, long long. Reach for int16_t/int64_t only when the exact width genuinely matters, such as packed structures. Never `long` — it's ambiguous platform to platform; use int or long long (or their unsigned equivalents). And I MEAN it, you very rarely (if at all) need to use int32_t, because `int` is always 32-bit, and `unsigned` is always 32-bit too, and `long long` is always 64-bit. 
- if the signedness doesn't matter, then for byte vectors (variable size) use std::vector<char> or vector<char> if in implementation files; for fixed-size arrays, use std::array<char, N>, array<char, N>, or simply char buf[N]. Avoid `std::byte` — it's a pain to work with and doesn't add anything useful. use size_t without std prefix, import via using if necessary.
- for constants use constexpr and UPPERCASE_SNAKE_CASE, i.e, constexpr unsigned SUBMIT_CLOSED = 1U << 31;
constexpr unsigned SUBMIT_COUNT_MASK = SUBMIT_CLOSED - 1;
- prefer the short limit constants — `INT64_MAX`, `LLONG_MAX`, `FLT_MAX` — over `std::numeric_limits<...>::max()` punctuation, and sometimes you can also use things like unsigned(-1) which do the job.
- use simple arrays instead of vectors, unless vectors are called for. you can use std::array for those places where neat iteration and length inquiry is desired.
- global and static variables are okay — mind initialisation order, lock only where read/write access actually needs it (often unnecessary for simple floats), and know the lifecycle and be comfortable with it
- in-place vector initialisation of arrays and SIMD types like float4{1.0f,2.0f,3.0f,4.0f} is permissible, when necessary - we can depend on having a modern GCC or clang compiler
- auto for type inference, to avoid repeating types
- function-style casts where allowed — `float(x)` rather than `static_cast<float>(x)` — and C-style casts for pointers and references when the outcome is the same: `(float&)target = 4.0f;`
- raw pointers and references for non-owning access; unique_ptr expresses ownership; shared_ptr only when ownership is genuinely shared
- use scope_exit from scopeguard.h (Alexandrescu-inspired; find it in our projects) for defer-style code, so deinitialisation follows initialisation
- early returns instead of deep nesting
- early continue, break, and return in loops instead of nested ifs
- no accessors where using the variable directly is meaningful
- utility and infrastructure classes: `noexcept` liberally, `[[nodiscard]]` on queries, `= delete` what must not copy, `final` on concrete classes
- no atomics where atomics aren't necessary. On our platforms, aligned 32- and 64-bit writes (pointers, integers, floats) are already atomic; when update order and immediate cache flushes don't matter (thread-completion flags, single async int/float parameter updates), volatile is enough to keep the compiler from optimising away reads. Code that never crosses a thread boundary rarely needs atomics at all. A counter written by one thread and read by others is a plain (or volatile) variable on our platforms; if you do use an atomic, `fetch_add` — never `store(load() + n)`
- no unbounded spin or retry loops — bound the count and complain loudly if the bound trips; a bounded loop cannot deadlock
- avoid byte-by-byte push_back into byte vectors (unless what you really need is a single byte push). You can preallocate the size you need, then assign in place. use (int &)something[index] = value; or memcpy, or whatever else that makes sense.
- don't contort code to satisfy hypothetical undefined-behaviour cases from the standard. We use GCC and clang on little-endian targets — usually arm64 or x64, arm32 rarely and only for embedded MCU work, not for Linux. Example: this is bad:
void appendLe32(std::vector<uint8_t> &bytes, uint32_t value) {
    for (unsigned shift = 0; shift < 32; shift += 8) bytes.push_back(uint8_t(value >> shift));
}
you possibly don't even need a function, as you can simply pre-extend the vector and just do a write in place (int &)bytes[index] = value; and even the vector itself can be vector<char> instead of vector<uint8_t> — the signedness doesn't matter, and it's easier to work with. even if the function were good, in the above function also it's necessary to have a new line before the loop body, as it's not reading well crammed like this in a single line.

- for internal structures where you need integer values and sizes do not matter (not creating gigabytes of data where we need to save things, or satify an external contract), prefer using native C types like int, instead of int16_t etc.
- for 32-bit floating constants when you need to use a suffix, use lowercase f suffix, i.e., 1.0f, 0.5f, 0.0f, etc. When not strictly necessary to use 32-bit floats for performance or data size, use double precision floating point constants by default.
- prefer snprintf, format, whatever SOTA is available over some ugly nonsense like std::setw(2) << std::setfill('0') << (index + 1) << '_' << ... — and this applies to whole structures too: build filenames, JSON, and other structured strings with `format`/`snprintf` appends, not `ostringstream` accumulation chains; the format template shows the output shape at a glance
- when you're sure that the size is not going to exceed 32-bit, don't even bother with size_t, use int instead bool process(const float *samples, int nsamples) instead of std::size_t etc.
- if you need some functions that are only used in one place as helpers, you can also use lambdas in a way, which gets optimised out by the compiler, instead of creating a separate function. Same, you can use lambdas that bind to the current context to avoid passing a lot of parameters to a function. If the performance/generated code is the same, readability should take precedence.
- errors are values by default. House idioms: `bool` + `string &error` out, or simply returning a `string` where empty means success — the string alone carries the signal, no `{bool, string}` pairs needed. Keep one idiom per subsystem; `optional<T>` means a legitimately absent value, not a failure. Exceptions are allowed when they're genuinely the best architecture — deep unwinding where threading error returns through every layer would be worse — but never the reflex default: parse with `strtoll`, not `stoll` in a try/catch; prefer a `begin()`/`init()` that reports over a throwing constructor

## Performance and DSP

- never write audio functions that process one sample at a time — it's incredibly slow. Processing functions take buffers in and out; the exception is constexpr and pure functions that take or modify no external state and get inlined
- `__restrict` on buffer pointers in DSP functions — arguments, temp pointers, and the like; the compiler optimises on the no-aliasing promise, so it needs to be used
- inside DSP inner loops, don't access member variables — cache everything needed in locals, which the compiler turns into registers, and write state back to members once after the loop
- in DSP functions that contain inner loops, write every member read and write as `this->x` — it marks the access as expensive and keeps it visible
- check for trivial cases before processing: parameter unchanged, gain 0 or 1 → early return, clear, or copy instead of running the loop; `if (dst == src) return;`
- conditions fixed for a whole block don't belong in inner loops — hoist them into `template<bool>` variants with `if constexpr`, dispatched once via a switch
- no heap allocation, locks, blocking calls, logging, or file/network I/O in the audio path - if you need to lock against some state, use try_lock (or its equivalent in whatever set of primitives you're using) - no locks that can cause priority inversion
- prefer multiplication over division where appropriate: `a = b * (1.0f / 1026.0f)` optimises out nicely
- double for floating-point parameters and general float variables; in inner loops and filters, use the type of the data
- in critical parts, prefer parallelisable code the compiler can fold into SIMD; GCC/clang-compatible intrinsics and vector types where hand optimisation is called for
- index, don't pointer-bump: `for (size_t i = 0; i < sampleCount; i++)` with `a[i]` — and `samp[i*2]`/`samp[i*2+1]`, scaled addressing is free — over `*p++` walks. Verified (GCC 15/clang 21, ARM64+x86): both forms usually vectorise identically, but indexing hands the compiler the trip count, access scale, and iteration independence directly; end-pointer loops make it reconstruct the count (SVE entry overhead), and several bumps per iteration can defeat clang's `__restrict` analysis into runtime alias checks and versioned loops (measured up to ~20% slower). The pointer form never produces better code than the index form can — index is the stable default, in DSP and elsewhere; when it matters, check the assembly at full optimisation
- in hot code use the compiler toolbox: `#pragma GCC unroll (N)` on fixed-count loops, `__builtin_assume_aligned` alongside `__restrict`, `__builtin_expect`/`__builtin_prefetch` in primitives. Block and ring sizes are powers of two, so indexing is `& (N - 1)`
- hot shared data is cache-line aligned (`alignas(64)`), padded against false sharing, with `static_assert` guarding layout invariants

## Working style

- write elegant, self-documenting code. add comments where the logic or reasoning behind it is not obvious, or when something that looks like a mistake but should stay (to prevent LLMs or people from 'fixing' it). always ask why you're adding something and understand it — no cargo cult, abstraction bloat, forced OOP, or things added "because good practice"
- before writing a new helper or utility, check whether the project already has one — reuse it rather than reinvent it
- keep files sensibly sized: pull utility functions out into helper files instead of growing multi-thousand-line monsters, but don't fragment the code into confetti either — common sense and readability
- include what you use, prune what you don't — a stale `<chrono>` or `<optional>` misleads the reader about what the file actually does
- no security theatre and no defensive theatre: don't validate conditions that can't occur, don't sanitise trusted internal data, don't wrap code in try/catch out of fear, don't add checks that defend against no real threat model. Code that fails loudly is easier to fix than code that hides failure
- validate at the edge, trust inside: external input is validated once, where it enters (parse/ingest/spec); after that, internal helpers trust their callers. Don't re-check invariants your own code established, don't test kernel/libc outputs that can't fail, don't write bespoke error prose for unreachable branches. `assert` documents an internal invariant; an error string is for failures an operator can act on
- respect the code already written and match its style, even where you'd do it differently
- surgical changes only: every changed line should trace to what was asked, for a reason you understand. Don't touch unrelated code for cosmetic purposes — the extra diff noise risks breaking things. Don't "improve" adjacent code, comments, or formatting as a side effect; never remove code or comments you don't fully understand; if you notice a genuine problem nearby, mention it instead of silently fixing it. Do clean up what your own change made unused, and when replacing something, replace it — don't leave the old path behind "just in case". If in doubt, confirm first
- don't run with silent assumptions: when a request is ambiguous, state the interpretation you're taking; push back when a simpler approach exists
- fight over-engineering with all your might: no corporate bloat (FizzBuzz Enterprise Edition is precisely what we avoid), no feature creep. Elegance doesn't mean sacrificing features. Avoid both horizontal slop (copy-paste replication) and vertical slop (concepts stacked upon concepts) — aim for the super-elegant balance
- when construction grows past a handful of positional dependencies or overload variants, gather the optional ones into a named options struct; nullable-pointer dependency bundles with implicit valid combinations are vertical slop
- if something is already implemented better than the plan suggests, document that and update the plan — don't make the code worse. The goal is a great system, not compliance with strict nonsense. Elegance of the code and the system architecture is the priority

## Preferred tools

Preferred make system for C++ projects is CMake with Ninja, it's also preferred to use ccache if it's available on the system. `ctest` exits 0 when it finds no tests; run it with `--no-tests=error`.
