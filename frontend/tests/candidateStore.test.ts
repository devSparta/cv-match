import { ApiError } from '../src/api/apiError';
import { CandidateStore } from '../src/state/candidateStore';
import type { CandidateApi } from '../src/api/mockApi';
import { assert, equal } from './assert';

// Отложенный Promise позволяет проверить защиту от позднего ответа.
const deferred = <T>() => {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
};

const api: CandidateApi = {
  register: async () => undefined,
  login: async () => ({ user_id: '1', email: 'learner-a@example.invalid' }),
  me: async () => ({ user_id: '1', email: 'learner-a@example.invalid' }),
  logout: async () => undefined,
  createAnalysis: async () => ({
    analysis_id: '1',
    vacancy_text: 'synthetic',
    created_at: '2026-01-01T00:00:01.000Z',
    score_source: 'random-v1',
    result: { score: 0 },
  }),
  listAnalyses: async () => ({ items: [] }),
  getAnalysis: async (analysisId: string) => ({
    analysis_id: analysisId,
    vacancy_text: `vacancy-${analysisId}`,
    created_at: '2026-01-01T00:00:01.000Z',
    score_source: 'random-v1',
    result: { score: Number(analysisId) },
  }),
};

const store = new CandidateStore(api);
await store.login('learner-a@example.invalid', 'synthetic-password');
equal(store.screen, 'list', 'успешный вход открывает историю');

const logoutFailureStore = new CandidateStore({
  ...api,
  logout: async () => {
    throw new Error('synthetic logout failure');
  },
});
await logoutFailureStore.login('learner-a@example.invalid', 'synthetic-password');
await logoutFailureStore.logout();
equal(logoutFailureStore.screen, 'list', 'при отказе logout экран сохраняется');
equal(logoutFailureStore.user?.user_id, '1', 'при отказе logout пользователь сохраняется');
equal(logoutFailureStore.authError, 'Не удалось выйти. Попробуйте ещё раз.', 'Неизвестный отказ logout получает безопасное сообщение');

const lateHistory = deferred<Awaited<ReturnType<CandidateApi['listAnalyses']>>>();
const logoutPending = deferred<void>();
const logoutRaceStore = new CandidateStore({
  ...api,
  listAnalyses: () => lateHistory.promise,
  logout: () => logoutPending.promise,
});
await logoutRaceStore.login('learner-a@example.invalid', 'synthetic-password');
const pendingHistory = logoutRaceStore.loadHistory();
const pendingLogout = logoutRaceStore.logout();
logoutPending.resolve();
await pendingLogout;
lateHistory.resolve({
  items: [{
    analysis_id: 'late',
    vacancy_text: 'late',
    created_at: '2026-01-01T00:00:03.000Z',
    score_source: 'random-v1',
    result: { score: 1 },
  }],
});
await pendingHistory;
equal(logoutRaceStore.screen, 'login', 'успешный logout закрывает экран');
equal(logoutRaceStore.items.length, 0, 'поздняя история не возвращает данные после logout');

// Два выбора завершаются в обратном порядке.
const first = deferred<Awaited<ReturnType<CandidateApi['getAnalysis']>>>();
const second = deferred<Awaited<ReturnType<CandidateApi['getAnalysis']>>>();
let calls = 0;
const raceApi: CandidateApi = {
  ...api,
  getAnalysis: () => {
    calls += 1;
    return calls === 1 ? first.promise : second.promise;
  },
};
const raceStore = new CandidateStore(raceApi);
await raceStore.login('learner-a@example.invalid', 'synthetic-password');
const oldRequest = raceStore.selectAnalysis('1');
const newRequest = raceStore.selectAnalysis('2');
second.resolve({
  analysis_id: '2',
  vacancy_text: 'new',
  created_at: '2026-01-01T00:00:02.000Z',
  score_source: 'random-v1',
  result: { score: 100 },
});
await newRequest;
first.resolve({
  analysis_id: '1',
  vacancy_text: 'old',
  created_at: '2026-01-01T00:00:01.000Z',
  score_source: 'random-v1',
  result: { score: 0 },
});
await oldRequest;
equal(raceStore.detail?.analysis_id, '2', 'поздний старый ответ игнорируется');

// Повторная отправка во время ожидания не создаёт второй вызов.
const pending = deferred<Awaited<ReturnType<CandidateApi['createAnalysis']>>>();
let createCalls = 0;
const createApi: CandidateApi = {
  ...api,
  createAnalysis: async () => {
    createCalls += 1;
    return pending.promise;
  },
};
const createStore = new CandidateStore(createApi);
await createStore.login('learner-a@example.invalid', 'synthetic-password');
const payload = {
  resumeFile: new File(['synthetic resume'], 'candidate.txt', { type: 'text/plain' }),
  vacancyText: 'synthetic',
};
const firstSubmit = createStore.createAnalysis(payload);
const secondSubmit = await createStore.createAnalysis(payload);
equal(secondSubmit, false, 'второй submit отклоняется до вызова API');
equal(createCalls, 1, 'API вызван только один раз');
pending.resolve({
  analysis_id: '1',
  vacancy_text: 'synthetic',
  created_at: '2026-01-01T00:00:01.000Z',
  score_source: 'random-v1',
  result: { score: 0 },
});
await firstSubmit;
assert(createStore.detail !== null, 'успешный submit показывает detail');

const loginPending = deferred<Awaited<ReturnType<CandidateApi['login']>>>();
let loginCalls = 0;

const loadingStore = new CandidateStore({
    ...api,
    login: () => {
        loginCalls += 1;

        return loginPending.promise;
    },
});

const firstLogin = loadingStore.login('learner-a@example.invalid', 'synthetic-password');

equal(loadingStore.authState, 'loading', 'Ожидание входа начинается до ответа');
equal(await loadingStore.login('learner-a@example.invalid', 'synthetic-password'), false, 'Повторный вход блокируется');
equal(loginCalls, 1, 'Повторный вход не вызывает API');

loginPending.resolve({ user_id: '1', email: 'learner-a@example.invalid' });
await firstLogin;

equal(loadingStore.authState, 'success', 'Успешный вход завершает ожидание');
equal(loadingStore.historyState, 'idle', 'Вход не подменяет состояние истории');

let failHistory = true;

const historyStore = new CandidateStore({
    ...api,
    listAnalyses: async () => {
        if (failHistory) {
            failHistory = false;

            throw new Error('Не удалось загрузить историю');
        }

        return { items: [] };
    },
});

await historyStore.login('learner-a@example.invalid', 'synthetic-password');
await historyStore.loadHistory();

equal(historyStore.historyState, 'error', 'Отказ истории отличается от пустого списка');
equal(historyStore.historyError, 'Не удалось загрузить историю. Повторите запрос.', 'Неизвестный отказ истории предлагает повтор');
equal(historyStore.authState, 'success', 'Отказ истории не меняет состояние входа');

await historyStore.loadHistory();

equal(historyStore.historyState, 'success', 'Историю можно запросить повторно');
equal(historyStore.historyError, '', 'Успех очищает предыдущую ошибку истории');
equal(historyStore.items.length, 0, 'Успешная пустая история остаётся пустой');

const registrationStore = new CandidateStore(api);

registrationStore.setScreen('create');
equal(registrationStore.screen, 'login', 'Защищённая панель недоступна без входа');

registrationStore.setScreen('register');
equal(registrationStore.screen, 'register', 'Регистрация доступна до входа');

await registrationStore.register('learner-b@example.invalid', 'synthetic-password');

equal(registrationStore.screen, 'login', 'После регистрации открыт вход');
equal(registrationStore.user, null, 'Регистрация не выполняет вход');
assert(registrationStore.authNotice !== '', 'После регистрации есть подтверждение');

const staleFailure = deferred<Awaited<ReturnType<CandidateApi['getAnalysis']>>>();
let selectionCalls = 0;

const staleFailureStore = new CandidateStore({
    ...api,
    getAnalysis: (id) => {
        selectionCalls += 1;

        return selectionCalls === 1 ? staleFailure.promise : api.getAnalysis(id);
    },
});

await staleFailureStore.login('learner-a@example.invalid', 'synthetic-password');

const failingSelection = staleFailureStore.selectAnalysis('1');

equal(staleFailureStore.detailState, 'loading', 'Выбор сразу показывает ожидание');
equal(staleFailureStore.detail, null, 'Во время ожидания не показывается старый результат');

await staleFailureStore.selectAnalysis('2');
staleFailure.reject(new Error('Ошибка старого запроса'));
await failingSelection;

equal(staleFailureStore.detail?.analysis_id, '2', 'Старый отказ не заменяет новый результат');
equal(staleFailureStore.detailState, 'success', 'Старый отказ не меняет состояние нового результата');
equal(staleFailureStore.detailError, '', 'Ошибка старого выбора не показывается');

const lateCreation = deferred<Awaited<ReturnType<CandidateApi['createAnalysis']>>>();
const logoutCreateStore = new CandidateStore({
    ...api,
    createAnalysis: () => lateCreation.promise,
});

await logoutCreateStore.login('learner-a@example.invalid', 'synthetic-password');

const creationBeforeLogout = logoutCreateStore.createAnalysis(payload);

equal(logoutCreateStore.createState, 'loading', 'Создание сразу показывает ожидание');

await logoutCreateStore.logout();
lateCreation.resolve(await api.createAnalysis(payload));
await creationBeforeLogout;

equal(logoutCreateStore.screen, 'login', 'Позднее создание не открывает защищённый экран после выхода');
equal(logoutCreateStore.detail, null, 'Позднее создание не возвращает данные после выхода');
equal(logoutCreateStore.createState, 'idle', 'Состояние создания сброшено после выхода');

const observedStates: string[] = [];
const { autorun } = await import('mobx');
const dispose = autorun(() => {
    observedStates.push(historyStore.historyState);
});

await historyStore.loadHistory();
dispose();

equal(observedStates.join(','), 'success,loading,success', 'MobX сообщает об ожидании и завершении');

let guardedLoginCalls = 0;
let guardedCreateCalls = 0;

const guardedStore = new CandidateStore({
    ...api,
    login: async () => {
        guardedLoginCalls += 1;

        return api.login({ email: 'learner-a@example.invalid', password: 'synthetic-password' });
    },
    createAnalysis: async () => {
        guardedCreateCalls += 1;

        return api.createAnalysis(payload);
    },
});

await guardedStore.login('invalid-email', '');

equal(guardedLoginCalls, 0, 'Неверный ввод входа не вызывает API');
assert(Boolean(guardedStore.authFieldErrors.email), 'Email отмечен до отправки');
assert(Boolean(guardedStore.authFieldErrors.password), 'Пароль отмечен до отправки');

await guardedStore.login('learner-a@example.invalid', 'synthetic-password');
await guardedStore.createAnalysis({ resumeFile: new File(['resume'], 'resume.exe'), vacancyText: 'Go' });

equal(guardedCreateCalls, 0, 'Неверный формат не вызывает API');
assert(Boolean(guardedStore.createFieldErrors.file), 'Ошибка формата находится у файла');

await guardedStore.createAnalysis({ ...payload, vacancyText: '   ' });

equal(guardedCreateCalls, 0, 'Пустая вакансия не вызывает API');
assert(Boolean(guardedStore.createFieldErrors.vacancy_text), 'Ошибка вакансии находится у текста');

let typedCreateCalls = 0;

const typedErrorStore = new CandidateStore({
    ...api,
    createAnalysis: async (input) => {
        typedCreateCalls += 1;

        if (typedCreateCalls === 1) {
            throw new ApiError('payload_too_large', 'Private SQL details', 413, 'file');
        }

        return api.createAnalysis(input);
    },
});

await typedErrorStore.login('learner-a@example.invalid', 'synthetic-password');
await typedErrorStore.createAnalysis(payload);

equal(typedErrorStore.createError, '', 'Ошибка файла не дублируется над формой');
assert(typedErrorStore.createFieldErrors.file?.includes('2 МБ') === true, '413 объясняется у файла');

await typedErrorStore.createAnalysis(payload);

equal(typedCreateCalls, 2, 'После отказа можно повторить тот же корректный ввод');
equal(typedErrorStore.createState, 'success', 'Повтор после отказа завершается успехом');
assert(!typedErrorStore.createFieldErrors.file, 'Повтор очищает старую ошибку файла');

const emailConflictStore = new CandidateStore({
    ...api,
    register: async () => {
        throw new ApiError('email_exists', 'private@example.invalid', 409, 'email');
    },
});

await emailConflictStore.register('learner@example.invalid', 'synthetic-password');

assert(Boolean(emailConflictStore.authFieldErrors.email), 'Занятый email отмечен у поля');
equal(emailConflictStore.authError, '', 'Ошибка email не дублируется над формой');

emailConflictStore.clearAuthFieldError('email');

equal(emailConflictStore.authFieldErrors.email, undefined, 'Редактирование email очищает прежний отказ');

console.log('candidate_store_tests=PASS');
