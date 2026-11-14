// Small helpers the canvas uses to describe a node while it is being edited. The authoritative versions (validation,
// generation) live in the Go backend; these only format what the user is typing.

/** `443`, `989, 1989`, `9000-9005` -> [443] / [989, 1989] / [9000..9005]. Bad tokens become NaN. */
export function parsePorts(text: string): number[] {
  return text
    .split(/[\s,]+/)
    .filter(Boolean)
    .flatMap((token) => {
      const range = /^(\d+)-(\d+)$/.exec(token);
      if (range) {
        const [from, to] = [Number(range[1]), Number(range[2])];
        return to >= from && to - from <= 1000 ? Array.from({ length: to - from + 1 }, (_, i) => from + i) : [Number.NaN];
      }
      return [/^\d+$/.test(token) ? Number(token) : Number.NaN];
    });
}

export function isPort(value: number): boolean {
  return Number.isInteger(value) && value >= 1 && value <= 65535;
}

export function slug(text: string): string {
  return text.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
}

/** What a protocol listens on. */
export function transportsOf(protocol: string): Array<'tcp' | 'udp'> {
  if (protocol === 'hysteria2' || protocol === 'tuic') return ['udp'];
  if (protocol === 'snell' || protocol === 'shadowsocks' || protocol === 'mixed' || protocol === 'socks') return ['tcp', 'udp'];
  return ['tcp'];
}

/** `{port}` on `sg.example.com` -> `8400.sg.example.com`. */
export function hostName(rule: string, base: string, protocol: string, port: number): string {
  const label = slug(rule.replace(/\{(\w+)\}/g, (whole, key: string) => (key === 'port' ? String(port) : key === 'protocol' ? protocol : whole)));
  return `${label}.${base}`;
}
