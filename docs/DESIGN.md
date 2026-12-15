# How it looks

The page is a printer's proof of your link: the picture on a blue sheet, with problems marked in red where they happen.

Two rules do most of the work:

- **Red means a problem.** If nothing is wrong, nothing is red. A crop that loses nothing is drawn in black.
- **Every mark points at something.** A box is a real crop at real scale. An underline is where the text stops. There is no other decoration.

## Tokens

All values are in [`internal/page/tokens.css`](../internal/page/tokens.css), which the page and the report load. `TestStylesheetUsesTokens` fails if a color is written anywhere else, apart from the colors inside cards that imitate an app.

| Token | Value | Use |
| --- | --- | --- |
| `--ink` | `#1b1b1b` | Text, rules, and anything that is fine |
| `--soft` | `#5a5f61` | Secondary text |
| `--blue` | `#a4dded` | The sheet, and placeholders to fill in |
| `--pale` | `#e2f3f8` | Behind tags |
| `--red` | `#d3202a` | Problems on white |
| `--red-on-blue` | `#a4121c` | Problem text on the blue sheet, where plain red is too faint to read |
| `--red-on-dark` | `#ff7a80` | Marks on dark cards |

**Type.** Schibsted Grotesk throughout. 34px for the sentence (27 on phones), 22 for the link, 20 for headings, 15 for text, 14 for notes. Cards use the system typeface, as the apps do. Tags use a monospace face because they are code.

**Space.** 4, 8, 12, 20, 30, 40. Page margins are 40px, 18 on phones.

**Lines.** 2px for controls, dividers and the recommended shape. 3px for the crop. No shadows. Corners are square except inside cards.

## Layout

- From 1180px: the blue sheet on the left, cards and tags on the right. The sheet stays in view while the cards scroll. If it is taller than the window, it scrolls to its end first.
- 700 to 1179px: the sentence beside its picture, then cards in two columns.
- Under 700px: one column. Labels move from the drawing into a key below it.

Cards are never wider than 346px, because the text is measured for that width.

## Components

`make kit` writes `kit.html`, which shows each one in every state.

- **Link box.** The largest control. Red border when the link could not be read.
- **Proof.** The dashed outline is 1200 by 630 at the same scale as the picture. It is left out when the picture is already that size.
- **Crop picker.** Radio buttons under the proof, shown only when apps crop differently. Pointing at a card does the same for as long as you point.
- **Card notes.** Red with a reason when something is wrong, grey when it is fine. Problems with the picture come first.
- **Tags.** Old in red with a line through it, new in bold, placeholders on blue.

## States

| State | What leads |
| --- | --- |
| First visit | What to do, the shape to aim for, and tags to start from |
| Checking | The site's name. After five seconds, that it is slow and when it will stop |
| Nothing to fix | That sentence, and the crop in black |
| A problem | The one that costs most. The marks and tags cover the rest |
| No picture | The empty dashed shape |
| No tags | The full set to add |
| Refused or unreachable | Why, and what to do next |

## Wording

Plain words, one fact per sentence. Say what is wrong and what it does.

- Do: "Small, because 575 wide is under 600"
- Do not: "Image dimensions suboptimal"
- Do: "That site could not be found."
- Do not: "Error: lookup failed"

## Accessibility

- Every state passes axe with no serious or critical issues, at desktop and phone width.
- The whole page works from the keyboard. After a check, focus moves to the sentence.
- Red always comes with words or a shape.
- Removed and added tags are read out as "Remove" and "Add".
- Nothing moves on its own.
