# Changelog

## Unreleased
- 2026-12-15: engine card operations and outline import (Task 9). `card_tree_add` checks the whole batch once (`skillmd.AddAll`) and, if refused, halves the batch to name the first failing card, so a refusal costs a few checks, not one per card. An outline import that changes the description raises the skill revision.
- 2026-12-15: card operations on SKILL.md (`skillmd`: update, rename, move, split, join, explode, delete, add and tree add) keep every byte of the cards they do not touch, and the tree they leave reads back the same: a generated heading is one level below its parent's (and not above the next sibling's), and a change that would nest cards differently on import, or deeper than six heading levels, is refused. A moved branch keeps its heading lines and spacing, shifted by its change of depth where that nests, so a move can be undone byte for byte. Titles are one line of 1 to 200 characters.
