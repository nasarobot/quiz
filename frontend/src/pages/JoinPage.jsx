import { useState } from 'react'
import { useNavigate } from 'react-router'

import JoinFields from '../components/live/JoinFields'
import PublicHeader from '../components/PublicHeader'
import { ROOM_CODE_LENGTH, validateJoin } from '../live/joinForm'
import { loadPlayer } from '../live/playerStorage'

/** / (the home page): enter a room code and a name, then go to /play/:roomCode. */
export default function JoinPage() {
  const navigate = useNavigate()
  const [roomCode, setRoomCode] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [errors, setErrors] = useState({})

  function handleSubmit(event) {
    event.preventDefault()
    // Already joined this room in this browser (e.g. came back to this page)? Then no name is needed:
    // the live page rejoins with the saved private_id.
    const rejoining = roomCode.length === ROOM_CODE_LENGTH && loadPlayer(roomCode) != null
    const found = validateJoin(roomCode, displayName, !rejoining)
    setErrors(found)
    if (Object.keys(found).length > 0) return
    navigate(`/play/${roomCode}`, { state: { displayName: displayName.trim() } })
  }

  return (
    <div className="min-h-screen flex flex-col">
      <PublicHeader />
      <main className="flex-1 grid place-items-center p-6">
        <form onSubmit={handleSubmit} className="card bg-base-200 w-full max-w-sm shadow-xl" noValidate>
          <div className="card-body">
            <h1 className="text-3xl font-bold mb-2">Join a game</h1>
            <JoinFields
              roomCode={roomCode}
              setRoomCode={setRoomCode}
              displayName={displayName}
              setDisplayName={setDisplayName}
              errors={errors}
            />
            <button type="submit" className="btn btn-primary btn-lg mt-4">
              Join
            </button>
          </div>
        </form>
      </main>
    </div>
  )
}
