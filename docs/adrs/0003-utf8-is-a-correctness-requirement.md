# 3. UTF-8 is a correctness requirement

Status: Accepted
Category: Cross-cutting rules

No truncation by bytes; every string function that can cut a value must cut on
rune boundaries. Long-title shortening was a UTF-8 bug, not a presentation
preference.
