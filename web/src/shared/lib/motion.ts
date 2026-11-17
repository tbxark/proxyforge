/** True when the user asked the system for less motion. Read at call time, so a changed preference applies next time. */
export function prefersReducedMotion(): boolean {
  return typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/** A duration for a camera move or other JS animation: the natural one, or none when the user asked for less motion. */
export function motionMs(ms: number): number {
  return prefersReducedMotion() ? 0 : ms;
}
