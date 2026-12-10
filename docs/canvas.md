# Canvas and side panel

## Side panel

- The "Node / Output / Deploy / Issues" tabs in the top bar share **one** panel: only one is shown at a time, and clicking another replaces it. Click the active tab to collapse. The canvas makes room, and panels never overlap.
- Double-click a node, or right-click -> "Edit details", opens Node. The server's "Deploy this server..." switches to Deploy and targets only that server.

## Canvas

- Drag on empty space to box-select. Shift or Cmd-click for multi-select. Cmd+A selects all. Esc clears the selection. Delete removes the selection.
- **Selecting a frame (click its header) selects all its members.** Align, distribute, and compact act on the members directly, and the frame re-wraps them afterward.
- **Selecting a frame together with other nodes treats the frame as one object:** align, distribute, and arrange move the whole frame, and members keep their relative positions. Selecting only one frame (or only its members) arranges the members inside it.
- With two or more nodes selected, an alignment toolbar appears: left / center / right, top / middle / bottom, horizontal / vertical distribute (3 or more), and horizontal / vertical compact. There is no global auto-layout.
- The top bar's "Snap to grid" snaps dragged nodes to a 20px grid.
- **Frames (Cmd+G):** select nodes and choose "Group" (a single node works too, via right-click or Cmd+G). This draws a titled frame around them. You can drag them together (drag the header) and collapse them. **Only cards of the same type can be grouped.** If the selection mixes types, "Group" is disabled. Frames have no color picker and use the color of their card type; the title defaults to the type name. **Frame size is not manually adjustable; it always wraps its members.** Drag a card onto a frame to add it, and drag a member out of the frame to remove it; content growing resizes the frame on release. Without dragging, right-click a card and use "Add to group" / "Move to group", or right-click a member and "Remove from group". Selecting a frame together with other cards and pressing Cmd+G adds those cards to that frame instead of making a new one.
  "Ungroup" (Shift+Cmd+G, or the header button) keeps the nodes. **Frames are only for layout: no ports, no effect on wires, deploys, or generated output.** Positions of members inside a frame are saved relative to the frame.
- Wires are always drawn under cards, so they never cover card content.
- **Cmd+S / Ctrl+S** saves the graph immediately (without waiting for autosave) and shows the result. It does not open the browser's "Save page" dialog.
- **Undo / redo:** Cmd+Z / Shift+Cmd+Z (Ctrl on Windows and Linux; Ctrl+Y also works). The top bar has buttons too. History records the graph itself (nodes, wires, positions, fields), not selection or automatic frame resizing. Continuous typing and a single drag each count as one step. Reloading the graph from disk (external edit) clears history. Cmd+Z inside an input field still undoes the input.
- **Context menus:**
  - Empty canvas: add a node here, undo / redo, select all, fit view, snap to grid.
  - Node: duplicate, select nodes of the same type, disconnect all wires, delete; add to / move to / remove from group. Servers can be disabled/enabled and written out to files. Subscriptions can write their files. With several nodes selected: group, align, and arrange.
  - Frame: collapse / expand, arrange members, ungroup.
  - Wire: delete wire.
- Panning: two-finger scroll, middle-mouse drag, or hold Space and drag (right-click is reserved for the menu).
