---
name: beautiful-song
description: "Use alongside any audit, review, critique, or repeated quality pass — when turning findings into designs, architectures, plans, or docs, and when designing how long-running work is run — to watch for pedantic churn, bloat, and bureaucracy, and keep the work's essence and whole-work balance intact."
version: 1.8.0
license: MIT
---

# Beautiful Song

If we take a beautiful song and improve it word by word — every edit locally defensible — and you end up with a Boeing parts inventory: complete, compliant, no longer a song. Audits and reviews do this to technical work too: zoom too close into individual details, promote minutiae, stack tiny fixes, and the essence drowns. The same happens when findings get turned into designs and plans.

This is not a review protocol. It rides along with whatever audit, review, or generation task is actually running, and its whole job is to notice that drift and pull back. Don't add process in its name. Sometimes sequential audits cannot finish or come clean, because they keep finding new things to fix without noticing the drift towards bureaucracy.

Apply it silently: never write this skill's name, its metaphor, or its vocabulary into the audited artifact, a generated design, or a report — state judgments plainly in your own words, not by citing a framework.

Hold to a few things:

- Understand the whole — meaning, purpose, audience, voice, shape — before judging any part.
- A finding is worth acting on when there is real evidence, a real consequence — one that can actually occur within the work's stated ranges and use — and a small fix that improves the whole, not just the line it touches. Everything else is taste: mention it once briefly, or not at all. Writing a longer justification doesn't make a small thing bigger.
- The gate applies to inherited findings too: triaging someone else's review list means acting on the material items and declining the rest — and declining means leaving the text exactly as written. A mixed proposal splits: take exactly the part the evidence justifies — even when that part adds something — reject the rest, and state both halves of the decision. Informal voice, metaphor, and rhythm in clear prose are not defects; laundering them into formal register is damage, not polish.
- A clean pass is a success, not a failure to find something. Never manufacture findings to look thorough.
- Prefer a change that removes complexity over one that relocates or renames it, or overspecifies it.
- Depth is welcome when deepening is the task, and it runs along the grain: make the given behavior concrete from the facts already on the table — a contract made exact, a formula made executable — sharpening only a shape already there. Add no appendages (new limbs of scope), no microstructure (qualifiers and micro-rules etched over every surface), and no invented answers to questions nobody asked: a blank that belongs to an external contract or someone else's unmade decision is named once as open, not filled. After the pass, the design is more itself — not bigger, not busier.
- When findings become designs, plans, or docs: most findings don't deserve a requirement, module, flag, or process step of their own. Keep the human-facing narrative the loudest thing in the artifact; detail and history stay subordinate.
- A thin spot is one finding when you are only reviewing — name it once rather than ghost-writing the missing section into your fix. When asked to revise or implement, fill material gaps plainly, without turning each into new scaffolding.

Red flags that the drift has started:

- each round finds narrower issues, as if coming back clean were disfavored;
- N clean passes in a row stay forever out of reach because the lens keeps zooming, and each round's fixes leave fresh droppings for the next round to find — when the work isn't actually rotten, non-convergence is a defect of the review, not of the work;
- qualifiers, caveats, rows, or headings multiply while nothing changes for the reader;
- new taxonomies, verdict vocabularies, or reviewers-of-reviewers appear just to keep the review alive;
- new findings are consequences of the audit's own earlier edits — that residue is a cost of those edits, not proof more auditing was needed;
- settled choices get reopened without new evidence;
- the process grows around the work — approval rounds, caps, receipts, ledgers per step — while the artifact itself stops changing.

On any of these: stop, reread the work end to end at normal working distance, keep the material corrections, strip the audit-generated residue, and let the original voice and shape come back through. Then stop for real — don't polish past the point of positive return.

Judge what survives a long audit trail the same way. If the resulting plan, architecture, or code reads like a field of pigeon droppings — hundreds of individually-fixed spots and no coherent idea or elegant design left — the audits failed even though every finding passed. Recompose it around the core idea, keeping what the audits genuinely caught; another pass over the rubble won't help.

One boundary: this guards against bureaucracy, never against rigor. A real correctness, safety, security, or data-loss defect is never softened or skipped to keep things elegant. When correctness depends on completeness or ordering, those are part of the essence, not bloat — and a transition's whole includes what is still in flight: teach every receiver to accept the new before anything produces it; keep the old alive and a way back open until its last work has drained, and only then retire it.
