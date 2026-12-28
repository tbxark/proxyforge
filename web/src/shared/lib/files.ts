import { toast } from 'sonner';
import { post } from '@/shared/api/client.ts';

export function downloadBlob(name: string, data: BlobPart, type = 'text/plain'): void {
  const url = URL.createObjectURL(new Blob([data], { type }));
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  link.click();
  URL.revokeObjectURL(url);
}

export async function exportDocument(name: string, document: unknown, format: 'json' | 'yaml') {
  if (format === 'json') {
    downloadBlob(name + '.json', JSON.stringify(document, null, 2) + '\n', 'application/json');
    return;
  }
  try {
    const { text } = await post<{ text: string }>('/api/export/yaml', document);
    downloadBlob(name + '.yaml', text, 'application/yaml');
  } catch (error) {
    toast.error(`Export failed: ${error instanceof Error ? error.message : String(error)}`);
  }
}

export function pickDocument(): Promise<File | null> {
  return new Promise((resolve) => {
    const input = document.createElement('input');
    input.type = 'file';
    input.accept = '.json,.yaml,.yml,application/json,application/yaml';
    input.onchange = () => resolve(input.files?.[0] ?? null);
    input.oncancel = () => resolve(null);
    input.click();
  });
}

export async function importDocument<T>(path: string, file: File): Promise<T> {
  const type = /\.ya?ml$/i.test(file.name) ? 'application/yaml' : 'application/json';
  return post<T>(path, await file.text(), type);
}
