/**
 * Where the "分叉自 …" divider belongs in a transcript.
 *
 * The chat view renders only the newest `renderLimit` turns, so the fork
 * boundary — the last turn copied from the parent — is usually near the *top*
 * of a forked conversation and gets paged out as the fork grows. Anchoring the
 * divider to nothing in that case would silently drop the only visible marker
 * that the turns above were inherited, so it sticks to the top of the visible
 * window instead.
 */
export const FORK_DIVIDER_TOP = "top";

/**
 * @param turnIds ids of every turn, oldest first
 * @param hiddenTurnCount how many leading turns are currently paged out
 * @param boundaryTurnId the copied turn the fork was cut at
 * @returns the turn whose bottom the divider follows, "top" when that turn is
 *   paged out, or null when there is no boundary turn in this transcript
 */
export function forkDividerAnchor(
  turnIds: readonly string[],
  hiddenTurnCount: number,
  boundaryTurnId: string,
): string | null {
  if (!boundaryTurnId) return null;
  const index = turnIds.indexOf(boundaryTurnId);
  if (index < 0) return null;
  return index < hiddenTurnCount ? FORK_DIVIDER_TOP : boundaryTurnId;
}
