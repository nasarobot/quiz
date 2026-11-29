// A player's saved identity for one room, so a reload or reconnect rejoins as the same
// participant (docs/ws-protocol.md → How a player's browser chooses join or rejoin).
// One localStorage entry per room code: quiz:player:K7QX2M → { private_id, public_id }.

function key(roomCode) {
  return `quiz:player:${roomCode.toUpperCase()}`
}

/** The saved { private_id, public_id } for this room, or null. */
export function loadPlayer(roomCode, storage = localStorage) {
  try {
    const saved = JSON.parse(storage.getItem(key(roomCode)))
    return saved?.private_id ? saved : null
  } catch {
    return null // missing or corrupted entry: treat as "not joined"
  }
}

export function savePlayer(roomCode, { private_id, public_id }, storage = localStorage) {
  storage.setItem(key(roomCode), JSON.stringify({ private_id, public_id }))
}

export function clearPlayer(roomCode, storage = localStorage) {
  storage.removeItem(key(roomCode))
}
