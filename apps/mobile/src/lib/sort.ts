/** Order by the user's own arrangement (mailboxes, spaces, tags). One definition for every screen. */
export const bySortOrder = (a: { sortOrder: number }, b: { sortOrder: number }): number => a.sortOrder - b.sortOrder;
