import { describe, expect, it } from 'vitest';
import type { Slot, Template } from './model.ts';
import { slotNameError, templateNameError } from './model.ts';

const template = (name: string): Template => ({ name, format: 'clash', body: '', slots: [] });
const slot = (name: string): Slot => ({ name, kind: 'text', default: '' });

describe('template and slot names', () => {
  it('accepts the current name and a free one, and refuses empty and taken names', () => {
    const all = [template('a'), template('b')];
    expect(templateNameError('a', all, 'a')).toBe('');
    expect(templateNameError('c', all, 'a')).toBe('');
    expect(templateNameError('  ', all, 'a')).not.toBe('');
    expect(templateNameError('b', all, 'a')).not.toBe('');
  });

  it('refuses slot names the backend cannot use as .Slots.<name>', () => {
    const all = [slot('header'), slot('hosts')];
    expect(slotNameError('header', all, 'header')).toBe('');
    expect(slotNameError('mac_header', all, 'header')).toBe('');
    for (const bad of ['', 'my-slot', '1st', 'a b', 'hosts']) expect(slotNameError(bad, all, 'header'), bad).not.toBe('');
  });
});
