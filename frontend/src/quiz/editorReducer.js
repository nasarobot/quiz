// State and state changes for the quiz editor, used with React's useReducer.
//
// A reducer is a plain function (state, action) => newState. Components never change the state
// directly; they dispatch an action like { type: 'setTitle', title: 'Capitals' } and the reducer
// returns the next state. All the editing rules live here, in one place, instead of being spread
// over event handlers. It must not modify the old state: every case returns new objects/arrays.

export const MIN_OPTIONS = 2
export const MAX_OPTIONS = 4
export const DEFAULT_TIME_LIMIT = 20

// Each question gets a key that stays the same while it's moved around, for React's list `key`.
// (Server question IDs change on every save, so they can't be used.)
let nextKey = 0
const newKey = () => `q${nextKey++}`

function blankQuestion() {
  return {
    key: newKey(),
    text: '',
    options: ['', ''],
    correct_index: 0,
    time_limit_seconds: DEFAULT_TIME_LIMIT,
  }
}

/** The state for a new quiz: no title, one empty question. */
export function newQuizState() {
  return { title: '', questions: [blankQuestion()], dirty: false }
}

/** Converts a quiz object from the API into editor state. */
function fromQuiz(quiz) {
  return {
    title: quiz.title,
    questions: quiz.questions.map((q) => ({
      key: newKey(),
      text: q.text,
      options: q.options,
      correct_index: q.correct_index,
      time_limit_seconds: q.time_limit_seconds,
    })),
    dirty: false,
  }
}

/** Converts editor state into the body of POST/PUT /api/quizzes (docs/rest-api.md → Quiz input). */
export function toQuizInput(state) {
  return {
    title: state.title,
    questions: state.questions.map((q) => ({
      text: q.text,
      options: q.options,
      correct_index: q.correct_index,
      // An emptied number field means "use the default" (the server fills in 20).
      ...(q.time_limit_seconds === '' ? {} : { time_limit_seconds: Number(q.time_limit_seconds) }),
    })),
  }
}

/** Returns a copy of the list with the item at index replaced by update(item). */
function replaceAt(list, index, update) {
  return list.map((item, i) => (i === index ? update(item) : item))
}

export function editorReducer(state, action) {
  switch (action.type) {
    // Loaded from or saved to the server: replaces everything and clears "unsaved changes".
    case 'loaded':
      return fromQuiz(action.quiz)

    case 'setTitle':
      return { ...state, title: action.title, dirty: true }

    case 'addQuestion':
      return { ...state, questions: [...state.questions, blankQuestion()], dirty: true }

    case 'removeQuestion':
      return {
        ...state,
        questions: state.questions.filter((_, i) => i !== action.index),
        dirty: true,
      }

    case 'moveQuestion': {
      const to = action.index + action.by // by: -1 = up, +1 = down
      if (to < 0 || to >= state.questions.length) return state
      const questions = [...state.questions]
      ;[questions[action.index], questions[to]] = [questions[to], questions[action.index]]
      return { ...state, questions, dirty: true }
    }

    // Changes plain fields of one question: text, correct_index or time_limit_seconds.
    case 'updateQuestion':
      return {
        ...state,
        questions: replaceAt(state.questions, action.index, (q) => ({ ...q, ...action.changes })),
        dirty: true,
      }

    case 'setOption':
      return {
        ...state,
        questions: replaceAt(state.questions, action.index, (q) => ({
          ...q,
          options: replaceAt(q.options, action.option, () => action.text),
        })),
        dirty: true,
      }

    case 'addOption':
      return {
        ...state,
        questions: replaceAt(state.questions, action.index, (q) =>
          q.options.length >= MAX_OPTIONS ? q : { ...q, options: [...q.options, ''] },
        ),
        dirty: true,
      }

    case 'removeOption':
      return {
        ...state,
        questions: replaceAt(state.questions, action.index, (q) => {
          if (q.options.length <= MIN_OPTIONS) return q
          // Keep the same option marked correct: options after the removed one shift up by one.
          // If the correct option itself is removed, the first option becomes correct.
          let correct = q.correct_index
          if (action.option === correct) correct = 0
          else if (action.option < correct) correct -= 1
          return {
            ...q,
            options: q.options.filter((_, i) => i !== action.option),
            correct_index: correct,
          }
        }),
        dirty: true,
      }

    default:
      throw new Error(`Unknown editor action: ${action.type}`)
  }
}
