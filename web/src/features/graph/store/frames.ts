// Pure helpers for canvas frames ("编组"): boxes drawn around nodes to keep the canvas tidy. A member's position is
// relative to its frame; everything here converts between that and absolute canvas coordinates.
import { CATEGORY_LABELS, categoryOf, defaultData } from '@/features/graph/model/index.ts';
import type { Category, FrameData, NodeKind } from '@/features/graph/model/index.ts';
import type { FlowNode } from './graph.ts';

export const FRAME_HEADER = 44;
const PAD = 32;
const GAP = 24;

const byId = (nodes: FlowNode[]) => new Map(nodes.map(n => [n.id, n]));

export function absolutePosition(node: FlowNode, nodes: FlowNode[]): { x: number; y: number } {
  const parent = node.parentId ? byId(nodes).get(node.parentId) : undefined;
  return parent ? { x: parent.position.x + node.position.x, y: parent.position.y + node.position.y } : node.position;
}

function size(node: FlowNode): { w: number; h: number } {
  return { w: node.measured?.width ?? node.width ?? 320, h: node.measured?.height ?? node.height ?? 300 };
}

interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

function frameBox(frame: FlowNode): Box {
  const data = frame.data as unknown as FrameData;
  return { x: frame.position.x, y: frame.position.y, w: frame.width ?? frame.measured?.width ?? data.width, h: frame.height ?? frame.measured?.height ?? data.height };
}

function centre(node: FlowNode, at: { x: number; y: number }): { x: number; y: number } {
  const { w, h } = size(node);
  return { x: at.x + w / 2, y: at.y + h / 2 };
}

function covers(box: Box, point: { x: number; y: number }): boolean {
  return point.x >= box.x && point.x <= box.x + box.w && point.y >= box.y && point.y <= box.y + box.h;
}

export function frameStyle(width: number, height: number) {
  return { width, height, pointerEvents: 'none' as const };
}

const categoryOfNode = (n: FlowNode): Category | undefined => categoryOf(n.type as NodeKind);

/** The categories of the selected nodes that could go into a frame (frames themselves are left out). */
export function groupableCategories(nodes: FlowNode[], selectedIds: Set<string>): Set<Category> {
  const found = new Set<Category>();
  for (const n of nodes) {
    const category = selectedIds.has(n.id) ? categoryOfNode(n) : undefined;
    if (category) found.add(category);
  }
  return found;
}

/** The one category a frame's members share, which gives the frame its colour; undefined for an empty frame or mixed members (an older file). */
export function frameCategory(nodes: FlowNode[], frameId: string): Category | undefined {
  const found = new Set(nodes.filter(n => n.parentId === frameId).map(categoryOfNode));
  const [only] = found;
  return found.size === 1 ? only : undefined;
}

/**
 * Puts the selected nodes into a new frame sized to fit them. Members that were in another frame are taken out of it.
 * Returns undefined when there is no node to group (a frame can hold just one) or the nodes are of different categories:
 * only cards of the same category can be framed together. The frame comes first in the array: parents must precede
 * their children for React Flow.
 */
export function groupNodes(nodes: FlowNode[], selectedIds: Set<string>, frameId: string): FlowNode[] | undefined {
  const members = nodes.filter(n => selectedIds.has(n.id) && n.type !== 'frame');
  const categories = groupableCategories(nodes, selectedIds);
  if (members.length < 1 || categories.size !== 1) return undefined;
  const boxes = members.map(n => ({ id: n.id, ...absolutePosition(n, nodes), ...size(n) }));
  const minX = Math.min(...boxes.map(b => b.x));
  const minY = Math.min(...boxes.map(b => b.y));
  const maxX = Math.max(...boxes.map(b => b.x + b.w));
  const maxY = Math.max(...boxes.map(b => b.y + b.h));
  const origin = { x: Math.round(minX - PAD), y: Math.round(minY - PAD - FRAME_HEADER) };
  const width = Math.round(maxX - minX + PAD * 2);
  const height = Math.round(maxY - minY + PAD * 2 + FRAME_HEADER);
  const data: FrameData = { ...defaultData('frame'), title: CATEGORY_LABELS[[...categories][0]!], width, height };
  const frame: FlowNode = {
    id: frameId,
    type: 'frame',
    position: origin,
    width,
    height,
    dragHandle: '.frame-drag-handle',
    style: frameStyle(width, height),
    selected: true,
    data: data as unknown as Record<string, unknown>,
  };
  const placed = new Map(boxes.map(b => [b.id, b]));
  const updated = nodes.map((n) => {
    const box = placed.get(n.id);
    if (!box) return n.selected ? { ...n, selected: false } : n;
    return { ...n, parentId: frameId, selected: false, position: { x: Math.round(box.x - origin.x), y: Math.round(box.y - origin.y) } };
  });
  return [frame, ...updated];
}

/**
 * Sizes every open frame to wrap its members (with padding and room for the header), and moves the frame's origin with
 * them: members keep their place on the canvas, only the box and their relative coordinates change. There is no manual
 * resizing. A frame whose members are not all measured yet is left alone; nothing changes (and the
 * same array comes back) when every frame already fits, so this is safe to call after any change.
 */
export function fitFrames(nodes: FlowNode[]): FlowNode[] {
  const next = new Map<string, FlowNode>();
  for (const frame of nodes) {
    if (frame.type !== 'frame') continue;
    const data = frame.data as unknown as FrameData;
    const members = nodes.filter(n => n.parentId === frame.id);
    if (members.length === 0 || members.some(m => !m.measured?.width || !m.measured?.height)) continue;
    const boxes = members.map(m => ({ x: frame.position.x + m.position.x, y: frame.position.y + m.position.y, w: m.measured!.width!, h: m.measured!.height! }));
    const minX = Math.min(...boxes.map(b => b.x));
    const minY = Math.min(...boxes.map(b => b.y));
    const origin = { x: Math.round(minX - PAD), y: Math.round(minY - PAD - FRAME_HEADER) };
    const width = Math.round(Math.max(...boxes.map(b => b.x + b.w)) - minX + PAD * 2);
    const height = Math.round(Math.max(...boxes.map(b => b.y + b.h)) - minY + PAD * 2 + FRAME_HEADER);
    if (origin.x === frame.position.x && origin.y === frame.position.y && width === frame.width && height === frame.height && width === data.width && height === data.height) continue;
    next.set(frame.id, { ...frame, position: origin, width, height, style: frameStyle(width, height), data: { ...frame.data, width, height } });
    members.forEach((m, i) => next.set(m.id, { ...m, position: { x: boxes[i]!.x - origin.x, y: boxes[i]!.y - origin.y } }));
  }
  return next.size === 0 ? nodes : nodes.map(n => next.get(n.id) ?? n);
}

/** Dissolves the frames: members keep their place on the canvas and the frames disappear. */
export function ungroupFrames(nodes: FlowNode[], frameIds: Set<string>): FlowNode[] {
  const lookup = byId(nodes);
  return nodes.flatMap((n) => {
    if (frameIds.has(n.id)) return [];
    if (!n.parentId || !frameIds.has(n.parentId)) return [n];
    const parent = lookup.get(n.parentId)!;
    const { parentId: _parentId, ...rest } = n;
    return [{ ...rest, position: { x: parent.position.x + n.position.x, y: parent.position.y + n.position.y } }];
  });
}

/** Only cards of the frame's category can join it; an empty frame takes the first card that comes along. */
export function frameAccepts(nodes: FlowNode[], frameId: string, node: FlowNode): boolean {
  const category = categoryOfNode(node);
  if (!category) return false;
  const members = nodes.filter(n => n.parentId === frameId);
  return members.length === 0 || members.every(m => categoryOfNode(m) === category);
}

/** The frames a card can move to: every frame of its category except the one it is in. */
export function framesForNode(nodes: FlowNode[], node: FlowNode): FlowNode[] {
  return nodes.filter(f => f.type === 'frame' && f.id !== node.parentId && frameAccepts(nodes, f.id, node));
}

/** The smallest frame whose box holds the card's centre, if the card may join it (keeps overlapping frames usable). */
function frameUnder(nodes: FlowNode[], node: FlowNode, at: { x: number; y: number }): FlowNode | undefined {
  const point = centre(node, at);
  let found: FlowNode | undefined;
  for (const frame of nodes) {
    if (frame.type !== 'frame' || !covers(frameBox(frame), point) || !frameAccepts(nodes, frame.id, node)) continue;
    if (!found || frameBox(frame).w * frameBox(frame).h < frameBox(found).w * frameBox(found).h) found = frame;
  }
  return found;
}

function withAbsolutePosition(node: FlowNode, at: { x: number; y: number }): FlowNode {
  const { parentId: _parentId, ...rest } = node;
  return { ...rest, position: { x: Math.round(at.x), y: Math.round(at.y) } };
}

/** Takes a card out of its frame; the card keeps its place on the canvas and the frame wraps the rest. */
export function detachFromFrame(nodes: FlowNode[], id: string): FlowNode[] {
  const node = nodes.find(n => n.id === id);
  if (!node?.parentId) return nodes;
  return nodes.map(n => (n.id === id ? withAbsolutePosition(n, absolutePosition(n, nodes)) : n));
}

/**
 * Puts cards into an existing frame (from nowhere or from another frame), keeping their arrangement and adding them
 * below the members already there. Returns undefined when the cards do not fit the frame's category, and the same
 * array when they are members already.
 */
export function moveIntoFrame(nodes: FlowNode[], frameId: string, ids: Set<string>): FlowNode[] | undefined {
  const frame = nodes.find(n => n.id === frameId && n.type === 'frame');
  if (!frame) return undefined;
  const incoming = nodes.filter(n => ids.has(n.id) && n.type !== 'frame' && n.parentId !== frameId);
  if (incoming.length === 0) return nodes;
  const category = categoryOfNode(incoming[0]!);
  if (!category || incoming.some(n => categoryOfNode(n) !== category)) return undefined;
  const members = nodes.filter(n => n.parentId === frameId);
  if (members.some(m => categoryOfNode(m) !== category)) return undefined;
  const boxes = incoming.map(n => ({ id: n.id, ...absolutePosition(n, nodes), ...size(n) }));
  const minX = Math.min(...boxes.map(b => b.x));
  const minY = Math.min(...boxes.map(b => b.y));
  const bottom = members.length === 0
    ? frame.position.y + FRAME_HEADER
    : Math.max(...members.map(m => frame.position.y + m.position.y + size(m).h));
  const x = frame.position.x + PAD;
  const y = bottom + GAP;
  const placed = new Map(boxes.map(b => [b.id, { x: Math.round(x + b.x - minX - frame.position.x), y: Math.round(y + b.y - minY - frame.position.y) }]));
  const next = nodes.map(n => {
    const at = placed.get(n.id);
    return at ? { ...n, parentId: frameId, position: at } : n;
  });
  return fitFrames(next);
}

/**
 * After a card is dropped: a free card whose centre landed in a frame joins it, and a member whose centre was dragged
 * out of its frame leaves it, keeping its place on the canvas. Frames themselves never move in or out.
 */
export function reparentOnDrop(nodes: FlowNode[], id: string): FlowNode[] {
  const node = nodes.find(n => n.id === id);
  if (!node || node.type === 'frame') return nodes;
  const at = absolutePosition(node, nodes);
  if (node.parentId) {
    const parent = nodes.find(n => n.id === node.parentId);
    if (!parent || covers(frameBox(parent), centre(node, at))) return nodes;
    const target = frameUnder(nodes, node, at);
    if (target) return nodes.map(n => (n.id === id ? { ...n, parentId: target.id, position: { x: Math.round(at.x - target.position.x), y: Math.round(at.y - target.position.y) } } : n));
    return nodes.map(n => (n.id === id ? withAbsolutePosition(n, at) : n));
  }
  const frame = frameUnder(nodes, node, at);
  if (!frame) return nodes;
  return nodes.map(n => (n.id === id ? { ...n, parentId: frame.id, position: { x: Math.round(at.x - frame.position.x), y: Math.round(at.y - frame.position.y) } } : n));
}

/**
 * Folds or unfolds a frame: its members stay on the canvas, with their wires, but show only their header and connection
 * points (see NodeShell). The frame re-wraps them once they have been measured at their new size.
 */
export function toggleFrame(nodes: FlowNode[], frameId: string): FlowNode[] {
  return nodes.map(n => (n.id === frameId && n.type === 'frame' ? { ...n, data: { ...n.data, collapsed: !(n.data as unknown as FrameData).collapsed } } : n));
}

export function framesIn(nodes: FlowNode[], ids: Iterable<string>): Set<string> {
  const wanted = new Set(ids);
  return new Set(nodes.filter(n => n.type === 'frame' && wanted.has(n.id)).map(n => n.id));
}

