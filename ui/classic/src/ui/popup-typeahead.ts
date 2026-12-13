import { findPopupTypeaheadMatch } from '../../piclaw/web-4.0.8/web/src/ui/popup-typeahead.js';

export { isPopupTypeaheadKey, updatePopupTypeaheadBuffer } from '../../piclaw/web-4.0.8/web/src/ui/popup-typeahead.js';

// Keep Gi's session picker prefix-first, even when the current row also
// contains the query. The vendored matcher already ranks prefix matches first.
export function resolvePopupTypeaheadMatch<T>(
  items: T[] | null | undefined,
  query: string | null | undefined,
  _currentIndex: number,
  getLabel: (item: T) => unknown,
): number {
  return findPopupTypeaheadMatch(items, query, 0, getLabel);
}
