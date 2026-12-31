// Browser credentials live in memory only; never in localStorage or IndexedDB.
const values = new Map<string, string>();
export async function secureGet(key: string) { return values.get(key) ?? null; }
export async function secureSet(key: string, value: string) { values.set(key, value); }
export async function secureDelete(key: string) { values.delete(key); }
