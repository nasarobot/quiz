/** A field's validation message from the server, shown under the input. Renders nothing if none. */
export default function FieldError({ message }) {
  if (!message) return null
  return <p className="text-error text-sm mt-1">{message}</p>
}
