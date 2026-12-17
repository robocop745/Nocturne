function compact(value: string) {
  return value.toLowerCase().replace(/[\s_-]+/g, '');
}

// Mirror search.MatchesTag. Only the displayed choices change, never the ID.
export function matchesTag(name: string, term: string) {
  if (name.toLowerCase().includes(term.trim().toLowerCase())) return true;
  const key = compact(name);
  const query = compact(term);
  return (
    query !== '' &&
    (key.includes(query) ||
      (Array.from(key).length >= 3 &&
        !key.endsWith('s') &&
        key + 's' === query))
  );
}
