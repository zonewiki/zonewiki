---
tags: [tour, example]
tldr: Every page is a Markdown file. This one shows what you can write.
---

# Writing a page

Every page is a Markdown file: plain text you can also edit outside Zonewiki, in any text editor.
Open the editor (**Edit**, or `e`) to see how this page is written; the preview beside it shows what you type as you type it.

## Text

Write **bold**, _italic_, ~~struck~~ and `code`.
A blank line starts a new paragraph.
Links go to [other websites](https://commonmark.org/help/) or, with double brackets, to [[tour/linking|other pages]].

## Lists and checkboxes

- an item
- another
  - one below it

1. first
2. second

- [x] tick a box right here on the page
- [ ] it saves without opening the editor

## A table

Click a column's header to sort it.

| Plant    | Sown   | Days to harvest |
|----------|--------|----------------:|
| Radish   | March  | 25              |
| Tomato   | April  | 80              |
| Pumpkin  | May    | 110             |

## Callouts

> [!NOTE]
> A quote that starts with a marker becomes a box.

> [!WARNING]
> The markers are NOTE, TIP, IMPORTANT, WARNING and CAUTION.

## Code

```python
def greet(name):
    return f"Hello, {name}!"
```

## A diagram

```mermaid
flowchart LR
  Idea --> Note --> Page
```

## Math

The area of a circle is $A = \pi r^2$.

## The top of the page

The lines between `---` at the top are the page's frontmatter: its tags and a one-line summary (`tldr`), shown under the title.
The first `# heading` is the page's title.

The manual's [Writing](/help/writing) chapter has the rest.
