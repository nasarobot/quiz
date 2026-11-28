import { MAX_OPTIONS, MIN_OPTIONS } from '../quiz/editorReducer'
import FieldError from './FieldError'

const OPTION_LETTERS = ['A', 'B', 'C', 'D']

/**
 * One question in the quiz editor. Every change is sent to the editor reducer through dispatch.
 * errors holds the server's field errors for the whole quiz; this card picks out its own keys,
 * e.g. "questions[2].text" (docs/rest-api.md → Quiz input).
 */
export default function QuestionCard({ question, index, total, errors, dispatch }) {
  const errorFor = (field) => errors[`questions[${index}].${field}`]
  const update = (changes) => dispatch({ type: 'updateQuestion', index, changes })

  return (
    <section className="card bg-base-200">
      <div className="card-body gap-3">
        <div className="flex items-center gap-2">
          <h2 className="text-lg font-semibold flex-1">
            Question <span className="font-mono">{index + 1}</span>
          </h2>
          <button
            type="button"
            className="btn btn-ghost btn-sm btn-square"
            title="Move up"
            aria-label="Move question up"
            disabled={index === 0}
            onClick={() => dispatch({ type: 'moveQuestion', index, by: -1 })}
          >
            ↑
          </button>
          <button
            type="button"
            className="btn btn-ghost btn-sm btn-square"
            title="Move down"
            aria-label="Move question down"
            disabled={index === total - 1}
            onClick={() => dispatch({ type: 'moveQuestion', index, by: 1 })}
          >
            ↓
          </button>
          <button
            type="button"
            className="btn btn-ghost btn-sm text-error"
            onClick={() => dispatch({ type: 'removeQuestion', index })}
          >
            Remove
          </button>
        </div>

        <div>
          <textarea
            className={`textarea w-full ${errorFor('text') ? 'textarea-error' : ''}`}
            placeholder="Question text"
            rows={2}
            maxLength={500}
            value={question.text}
            onChange={(e) => update({ text: e.target.value })}
          />
          <FieldError message={errorFor('text')} />
        </div>

        <div className="flex flex-col gap-2">
          <p className="text-sm text-base-content/70">Options — select the correct one</p>
          {question.options.map((option, i) => (
            <div key={i}>
              <div className="flex items-center gap-2">
                <input
                  type="radio"
                  className="radio radio-success"
                  name={`correct-${question.key}`}
                  aria-label={`Option ${OPTION_LETTERS[i]} is correct`}
                  checked={question.correct_index === i}
                  onChange={() => update({ correct_index: i })}
                />
                <span className="font-mono w-4">{OPTION_LETTERS[i]}</span>
                <input
                  type="text"
                  className={`input flex-1 ${errorFor(`options[${i}]`) ? 'input-error' : ''}`}
                  placeholder={`Option ${OPTION_LETTERS[i]}`}
                  maxLength={200}
                  value={option}
                  onChange={(e) => dispatch({ type: 'setOption', index, option: i, text: e.target.value })}
                />
                <button
                  type="button"
                  className="btn btn-ghost btn-sm btn-square"
                  title="Remove option"
                  aria-label={`Remove option ${OPTION_LETTERS[i]}`}
                  disabled={question.options.length <= MIN_OPTIONS}
                  onClick={() => dispatch({ type: 'removeOption', index, option: i })}
                >
                  ✕
                </button>
              </div>
              <FieldError message={errorFor(`options[${i}]`)} />
            </div>
          ))}
          <FieldError message={errorFor('options')} />
          <FieldError message={errorFor('correct_index')} />
          {question.options.length < MAX_OPTIONS && (
            <button
              type="button"
              className="btn btn-ghost btn-sm self-start"
              onClick={() => dispatch({ type: 'addOption', index })}
            >
              + Add option
            </button>
          )}
        </div>

        <div>
          <label className="flex items-center gap-2">
            <span className="text-sm text-base-content/70">Time limit</span>
            <input
              type="number"
              className={`input input-sm w-20 font-mono ${errorFor('time_limit_seconds') ? 'input-error' : ''}`}
              min={5}
              max={120}
              value={question.time_limit_seconds}
              onChange={(e) => update({ time_limit_seconds: e.target.value })}
            />
            <span className="text-sm text-base-content/70">seconds (5–120)</span>
          </label>
          <FieldError message={errorFor('time_limit_seconds')} />
        </div>
      </div>
    </section>
  )
}
