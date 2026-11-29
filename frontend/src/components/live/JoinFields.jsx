import FieldError from '../FieldError'
import { MAX_NAME_CHARS, ROOM_CODE_LENGTH } from '../../live/joinForm'

/**
 * The shared fields: room code (optional, when it is already known from the URL) and name.
 * Used by this page and by the live page when it needs a name.
 */
export default function JoinFields({ roomCode, setRoomCode, displayName, setDisplayName, errors, showRoomCode = true }) {
  return (
    <>
      {showRoomCode && (
        <fieldset className="fieldset">
          <legend className="fieldset-legend">Room code</legend>
          <input
            className={`input input-lg w-full font-mono tracking-[0.3em] uppercase ${errors.roomCode ? 'input-error' : ''}`}
            value={roomCode}
            onChange={(e) => setRoomCode(e.target.value.toUpperCase().replace(/\s/g, ''))}
            maxLength={ROOM_CODE_LENGTH}
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            autoFocus
          />
          <FieldError message={errors.roomCode} />
        </fieldset>
      )}
      <fieldset className="fieldset">
        <legend className="fieldset-legend">Your name</legend>
        <input
          className={`input input-lg w-full ${errors.displayName ? 'input-error' : ''}`}
          value={displayName}
          onChange={(e) => setDisplayName(e.target.value)}
          maxLength={MAX_NAME_CHARS}
          autoComplete="nickname"
          autoFocus={!showRoomCode}
        />
        <FieldError message={errors.displayName} />
      </fieldset>
    </>
  )
}
