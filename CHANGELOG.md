# Changelog

## Unreleased
- 2026-12-15: card operations on SKILL.md (`skillmd`: update, rename, move, split, join, explode, delete, add and tree add) keep every byte of the cards they do not touch. A moved branch keeps its heading lines and spacing, with one `#` more or fewer per level of depth change, so a move can be undone byte for byte; split and join keep the source blank lines and tails. Titles are one line of 1 to 200 characters.
