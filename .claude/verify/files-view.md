# Files view

## What exists

The right panel's Files view: the folder's tree beside the open file. A markdown file shows as source or rendered, with the toggle in its bar. Code, in the source view and in a rendered file's code blocks, is drawn by `@pierre/diffs` in a shadow root.

## How a user reaches it

The right panel's Files row (letter F), then a file in the tree.

## How to drive it

On the mock front end: `cd desktop/frontend && npx vite --port <port>`. `docs/config.md` has a code block; *Show rendered* renders it. The tree's rows are `[data-item-path]` in the shadow root of `file-tree-container`, and the code's scroller is `[data-code]` in that of `diffs-container`.

## What goes wrong

- A system scrollbar under code shows only when macOS always shows scrollbars, as with a mouse connected. Read the scroller's `scrollbar-color`, which must be `auto`, or load the page in a `WKWebView` run with `-AppleShowScrollBars Always`.
