import { useEffect, useRef } from 'react'

/**
 * A yes/no modal, e.g. "Delete quiz?". Uses DaisyUI's modal on the native <dialog> element:
 * React decides when it is open, and the effect below calls the browser's showModal()/close().
 *
 * Pressing Escape closes a <dialog> by itself; the 'close' event reports that back as onCancel.
 */
export default function ConfirmDialog({ open, title, children, confirmLabel, busy, onConfirm, onCancel }) {
  const ref = useRef(null)

  useEffect(() => {
    const dialog = ref.current
    if (open && !dialog.open) dialog.showModal()
    if (!open && dialog.open) dialog.close()
  }, [open])

  return (
    <dialog ref={ref} className="modal" onClose={onCancel}>
      <div className="modal-box">
        <h3 className="text-lg font-bold">{title}</h3>
        <div className="py-4">{children}</div>
        <div className="modal-action">
          <button className="btn btn-ghost" onClick={onCancel} disabled={busy}>
            Cancel
          </button>
          <button className="btn btn-error" onClick={onConfirm} disabled={busy}>
            {busy && <span className="loading loading-spinner loading-sm" />}
            {confirmLabel}
          </button>
        </div>
      </div>
    </dialog>
  )
}
