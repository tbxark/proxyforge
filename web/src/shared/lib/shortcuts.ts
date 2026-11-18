/** Platform-aware modifier symbols for tooltips, shortcut hints, and menus. */
export const IS_MAC = typeof navigator !== 'undefined' && navigator.platform.includes('Mac');
export const MOD = IS_MAC ? '⌘' : 'Ctrl+';
export const SHIFT_MOD = IS_MAC ? '⇧⌘' : 'Ctrl+Shift+';
export const SHIFT_KEY = IS_MAC ? '⇧' : 'Shift+';
