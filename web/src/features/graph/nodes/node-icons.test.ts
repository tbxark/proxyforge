import { describe, expect, it } from 'vitest';
import { NODE_META } from './nodes.tsx';

describe('node icons', () => {
  it('gives every node kind its own icon, so the add menu and the canvas never repeat one', () => {
    const icons = Object.values(NODE_META).map(meta => meta.icon);
    expect(new Set(icons).size).toBe(icons.length);
  });
});
