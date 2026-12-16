---
tags: visual, editor
tldr: >
  Every piece of Zonewiki's syntax on one page,
  for the visual editor's round trip.
sources: [[docs/manual/writing]], https://example.org/spec
---
# Zonewiki's syntax

A paragraph with **bold**, *italic*, _also italic_, ~~struck~~, `code`, a [link](https://example.org) and a bare URL https://example.org/path.
A second line in the same paragraph, with a mention of @anna and a hard break\
after a backslash.

## Wikilinks

See [[journal/2026-12]], [[Garden Plan|the garden plan]] and [[howto/backups#Restore]].
A link to [[#Tables]] on this page.

## Checklists

- [x] Book the room <!--d:2026-12-01T18:30:00-->
- [x] Send the invitation <!--t:2026-11-28T09:00:00 d:2026-12-02T10:15:00-->
- [ ] Print the agenda
  - [ ] Copies for guests
- [ ] Ask [[people/anna|Anna]] about the projector

* A star bullet
* Another one
    * nested by four spaces

1) First
2) Second

## Tables

| Item | Owner | Link |
|------|-------|------|
| Chairs | Ben | [[house/inventory\|inventory]] |
| Beamer | Anna | [[people/anna]] |

## Footnotes

The council meets monthly.[^1] Its minutes are public.[^note]

[^1]: Usually on the first Tuesday.
[^note]: Since 2024, on the town's website.

## Definition list

Quorum
: Half of the members, plus one.

## Callout

> [!NOTE]
> Motions must arrive a week before the meeting.

> A plain quote, with *emphasis*.

## Math

Inline math $x_1 + x_2 = \frac{a}{b}$ and prices like $5 and $6 stay text.

$$
\sum_{i=1}^{n} i = \frac{n(n+1)}{2}
$$

## Diagram

```mermaid
graph LR
  A[Motion] --> B{Vote}
  B -->|yes| C[Adopted]
```

## Raw HTML

<details>
<summary>More</summary>

Hidden *details* here.

</details>

Text with <kbd>Ctrl</kbd>+<kbd>S</kbd> and a <span style="color:#b00">red word</span>.

<!-- A note for editors: keep this page short. -->

## Tasks

The next step is [[task:3f2a9c1e]], and the open ones:

[[tasks: #council]]

![Logo|300](/_assets/logo.png)

A reference link to [the spec][spec].

[spec]: https://example.org/spec "The spec"

---

Last line, after a rule.
