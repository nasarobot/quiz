// Join-form rules shared by the join page and the live page's name form.

export const ROOM_CODE_LENGTH = 6
export const MAX_NAME_CHARS = 30

/**
 * Checks the join form. The server checks again; this just gives instant feedback.
 * Returns { roomCode?, displayName? } messages, empty when valid.
 */
export function validateJoin(roomCode, displayName, needsName) {
  const errors = {}
  if (!/^[A-Z0-9]{6}$/.test(roomCode)) errors.roomCode = `Enter the ${ROOM_CODE_LENGTH}-character room code`
  const name = displayName.trim()
  if (needsName && (name.length < 1 || [...name].length > MAX_NAME_CHARS)) {
    errors.displayName = `Name must be 1–${MAX_NAME_CHARS} characters`
  }
  return errors
}
