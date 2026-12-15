/** Normalize HDFS paths returned as full URIs (hdfs://authority/path) or plain paths. */
export function hdfsPath(raw: string): string {
  const value = raw.trim();
  if (!value) return '/';
  const separator = value.indexOf('://');
  let pathPart = value;
  if (separator > 0) {
    const rest = value.slice(separator + 3);
    const slash = rest.indexOf('/');
    pathPart = slash >= 0 ? rest.slice(slash) : '/';
  }
  const collapsed = pathPart.replace(/\/{2,}/g, '/');
  if (collapsed.length > 1) return collapsed.replace(/\/+$/, '') || '/';
  return collapsed || '/';
}
