export function extractError(err: unknown, fallback = 'Unbekannter Fehler'): string {
  if (typeof err === 'string' && err.trim()) {
    return err.trim();
  }
  if (typeof err === 'object' && err !== null) {
    const record = err as Record<string, unknown>;
    const nested = record['error'];
    if (typeof nested === 'string' && nested.trim()) {
      return nested.trim();
    }
    if (typeof nested === 'object' && nested !== null) {
      const nestedRecord = nested as Record<string, unknown>;
      const nestedErr = nestedRecord['error'];
      if (typeof nestedErr === 'string' && nestedErr.trim()) {
        return nestedErr.trim();
      }
      const nestedMsg = nestedRecord['message'];
      if (typeof nestedMsg === 'string' && nestedMsg.trim()) {
        return nestedMsg.trim();
      }
    }
    const msg = record['message'];
    if (typeof msg === 'string' && msg.trim()) {
      return msg.trim();
    }
  }
  return fallback;
}
