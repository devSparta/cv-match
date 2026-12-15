import { ApiError } from '../src/api/apiError';
import { CandidateStore } from '../src/state/candidateStore';
import { createMockApi, type CandidateApi } from '../src/api/mockApi';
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

const failedAnalysisRequestId = 'c0bb28eef0014908a12ab909133b1f91';
const analysisFailureStore = new CandidateStore({
    ...api,
    createAnalysis: async () => {
        throw new ApiError('analysis_timeout', 'Private dependency details', 422, undefined, failedAnalysisRequestId);
    },
});
await analysisFailureStore.login('learner-a@example.invalid', 'synthetic-password');
await analysisFailureStore.createAnalysis(payload);
equal(
    analysisFailureStore.createError,
    'Анализ не уложился в отведённое время. Попробуйте запустить его снова.',
    'При таймауте форма показывает текст ошибки без номера запроса',
);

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

const pendingSession = deferred<Awaited<ReturnType<CandidateApi['me']>>>();
let sessionChecks = 0;
let blockedLoginCalls = 0;

const sessionStore = new CandidateStore({
    ...api,
    me: () => {
        sessionChecks += 1;

        return pendingSession.promise;
    },
    login: async (input) => {
        blockedLoginCalls += 1;

        return api.login(input);
    },
});

equal(sessionStore.sessionState, 'idle', 'До проверки вход ещё не подтверждён');

const sessionCheck = sessionStore.checkSession();

equal(sessionStore.sessionState, 'loading', 'Проверка сразу показывает ожидание');
equal(sessionStore.user, null, 'До ответа пользователь не считается вошедшим');
equal(await sessionStore.checkSession(), false, 'Параллельная проверка не запускается');
equal(sessionChecks, 1, 'Повтор эффекта не создаёт второй запрос me');

sessionStore.setScreen('register');

equal(sessionStore.screen, 'login', 'Во время проверки панели не переключаются');
equal(await sessionStore.login('learner-a@example.invalid', 'synthetic-password'), false, 'Вход ждёт завершения проверки');
equal(blockedLoginCalls, 0, 'Проверка и вход не вызывают API одновременно');

pendingSession.resolve(await api.me());

equal(await sessionCheck, true, 'Действующий сеанс подтверждается');
equal(sessionStore.sessionState, 'success', 'Проверка завершена');
equal(sessionStore.screen, 'list', 'Подтверждённый вход открывает рабочее пространство');
equal(sessionStore.user?.user_id, '1', 'Проверка сохраняет пользователя');

const anonymousStore = new CandidateStore({
    ...api,
    me: async () => {
        throw new ApiError('unauthorized', 'No session', 401);
    },
});

equal(await anonymousStore.checkSession(), false, 'Нет сеанса не считается входом');
equal(anonymousStore.sessionState, 'success', 'Отсутствие сеанса завершает проверку');
equal(anonymousStore.sessionError, '', 'Обычный гость не получает ошибку сервиса');
equal(anonymousStore.authError, '', 'Первое открытие входа не пугает гостя ошибкой');
equal(anonymousStore.screen, 'login', 'Гостю доступен вход');

let bootstrapAttempts = 0;

const retrySessionStore = new CandidateStore({
    ...api,
    me: async () => {
        bootstrapAttempts += 1;

        if (bootstrapAttempts === 1) {
            throw new Error('Private SQL details');
        }

        return api.me();
    },
});

await retrySessionStore.checkSession();

equal(retrySessionStore.sessionState, 'error', 'Сбой сервиса отличается от гостевого входа');
assert(retrySessionStore.sessionError !== '', 'Есть причина и действие повтора');
assert(!retrySessionStore.sessionError.includes('SQL'), 'Внутренние детали не показываются');
equal(await retrySessionStore.register('new@example.invalid', 'synthetic-password'), false, 'До успешной проверки регистрация не запускается');

equal(await retrySessionStore.checkSession(), true, 'Проверку можно повторить после сбоя');
equal(retrySessionStore.sessionError, '', 'Повтор очищает старую ошибку проверки');
equal(retrySessionStore.sessionState, 'success', 'Успешный повтор открывает приложение');

const historyBeforeExpiry = deferred<Awaited<ReturnType<CandidateApi['listAnalyses']>>>();

const expiredBootstrapStore = new CandidateStore({
    ...api,
    me: async () => {
        throw new ApiError('session_expired', 'Expired mock session', 401);
    },
    listAnalyses: () => historyBeforeExpiry.promise,
});

await expiredBootstrapStore.login('learner-a@example.invalid', 'synthetic-password');
await expiredBootstrapStore.selectAnalysis('1');

const obsoleteHistory = expiredBootstrapStore.loadHistory();

await expiredBootstrapStore.checkSession();

historyBeforeExpiry.resolve({ items: [await api.getAnalysis('1')] });
await obsoleteHistory;

equal(expiredBootstrapStore.sessionState, 'success', 'Истёкший сеанс завершает проверку');
equal(expiredBootstrapStore.user, null, 'Пользователь сбрасывается после подтверждённого 401');
equal(expiredBootstrapStore.detail, null, 'Защищённый результат удаляется');
equal(expiredBootstrapStore.items.length, 0, 'Поздняя история не возвращает данные после 401');
equal(expiredBootstrapStore.screen, 'login', 'Истечение открывает вход');
assert(expiredBootstrapStore.authError.includes('истёк'), 'На входе объясняется истечение срока');

for (const status of [403, 500]) {
    const unavailableSessionStore = new CandidateStore({
        ...api,
        me: async () => {
            throw new ApiError('internal_error', 'Private path', status);
        },
    });

    await unavailableSessionStore.login('learner-a@example.invalid', 'synthetic-password');
    await unavailableSessionStore.selectAnalysis('1');
    await unavailableSessionStore.checkSession();

    equal(unavailableSessionStore.sessionState, 'error', 'Отказ без 401 предлагает повтор проверки');
    equal(unavailableSessionStore.user?.user_id, '1', 'Сбой проверки не отбрасывает известного пользователя');
    equal(unavailableSessionStore.detail?.analysis_id, '1', 'Сбой проверки сохраняет полученные данные');
    equal(unavailableSessionStore.screen, 'detail', 'Сбой проверки не подменяет экран входом');
}

for (const status of [401, 403, 500]) {
    for (const method of ['listAnalyses', 'createAnalysis', 'getAnalysis', 'logout'] as const) {
        const controlledApi: CandidateApi = {
            ...api,
            listAnalyses: async () => ({ items: [await api.getAnalysis('1')] }),
        };

        const protectedStore = new CandidateStore(controlledApi);

        await protectedStore.checkSession();
        await protectedStore.loadHistory();
        await protectedStore.selectAnalysis('1');

        const code = status === 401
            ? 'session_expired'
            : status === 403 ? 'forbidden' : 'internal_error';

        controlledApi[method] = async () => {
            throw new ApiError(code, 'Private SQL details', status);
        };

        let result = true;
        let expectedScreen = 'detail';

        switch (method) {
            case 'listAnalyses':
                protectedStore.setScreen('list');
                expectedScreen = 'list';
                result = await protectedStore.loadHistory();
                break;
            case 'createAnalysis':
                protectedStore.setScreen('create');
                expectedScreen = 'create';
                result = await protectedStore.createAnalysis(payload);
                break;
            case 'getAnalysis':
                result = await protectedStore.selectAnalysis('1');
                break;
            case 'logout':
                result = await protectedStore.logout();
                break;
        }

        equal(result, false, 'Отказ защищённой операции не считается успехом');

        if (status === 401) {
            equal(protectedStore.user, null, '401 удаляет пользователя');
            equal(protectedStore.screen, 'login', '401 открывает вход из любой защищённой операции');
            equal(protectedStore.sessionState, 'success', 'После 401 проверка не блокирует форму входа');
            equal(protectedStore.authState, 'idle', 'После 401 вход доступен');
            equal(protectedStore.items.length, 0, '401 очищает историю');
            equal(protectedStore.detail, null, '401 очищает результат');
            equal(protectedStore.selectedId, null, '401 очищает выбранный ID');
            equal(protectedStore.historyState, 'idle', '401 сбрасывает состояние истории');
            equal(protectedStore.createState, 'idle', '401 сбрасывает состояние создания');
            equal(protectedStore.detailState, 'idle', '401 сбрасывает состояние результата');
            assert(protectedStore.authError.includes('истёк'), 'Причина 401 видна на входе');
        } else {
            equal(protectedStore.user?.user_id, '1', '403 и 500 не завершают сеанс');
            equal(protectedStore.screen, expectedScreen, '403 и 500 сохраняют текущий экран');
            equal(protectedStore.items.length, 1, '403 и 500 сохраняют историю');
            assert(![
                protectedStore.authError,
                protectedStore.historyError,
                protectedStore.createError,
                protectedStore.detailError,
            ].join(' ').includes('SQL'), 'Техническое сообщение не раскрывается');
        }
    }
}

const invalidLoginStore = new CandidateStore({
    ...api,
    login: async () => {
        throw new ApiError('invalid_credentials', 'Invalid credentials', 401);
    },
});

await invalidLoginStore.login('learner-a@example.invalid', 'wrong-password');

equal(invalidLoginStore.authState, 'error', '401 при неверном пароле остаётся ошибкой входа');
assert(invalidLoginStore.authError.includes('email или пароль'), 'Неверный пароль не выдаётся за истечение сеанса');

const currentUserAfterLogin = {
    user_id: '2',
    email: 'learner-b@example.invalid',
};

const lateProtectedHistory = deferred<Awaited<ReturnType<CandidateApi['listAnalyses']>>>();
const lateProtectedDetail = deferred<Awaited<ReturnType<CandidateApi['getAnalysis']>>>();
const lateProtectedCreation = deferred<Awaited<ReturnType<CandidateApi['createAnalysis']>>>();

const protectedRaceStore = new CandidateStore({
    ...api,
    login: async () => currentUserAfterLogin,
    listAnalyses: () => lateProtectedHistory.promise,
    getAnalysis: () => lateProtectedDetail.promise,
    createAnalysis: () => lateProtectedCreation.promise,
    logout: async () => {
        throw new ApiError('unauthorized', 'Session revoked', 401);
    },
});

await protectedRaceStore.checkSession();
protectedRaceStore.setScreen('create');

const oldCreation = protectedRaceStore.createAnalysis(payload);
const oldHistory = protectedRaceStore.loadHistory();
const oldDetail = protectedRaceStore.selectAnalysis('1');

await protectedRaceStore.logout();

assert(protectedRaceStore.authError.includes('Войдите'), 'Общий 401 предлагает войти снова');

await protectedRaceStore.login(currentUserAfterLogin.email, 'synthetic-password');

lateProtectedCreation.resolve(await api.createAnalysis(payload));
lateProtectedHistory.resolve({ items: [await api.getAnalysis('1')] });
lateProtectedDetail.reject(new ApiError('session_expired', 'Old session', 401));

await Promise.all([oldCreation, oldHistory, oldDetail]);

equal(protectedRaceStore.user?.user_id, '2', 'Поздний 401 не завершает новый вход');
equal(protectedRaceStore.screen, 'list', 'Позднее создание не переключает экран нового пользователя');
equal(protectedRaceStore.detail, null, 'Старый результат не возвращается после повторного входа');
equal(protectedRaceStore.items.length, 0, 'Старая история не возвращается после повторного входа');
equal(protectedRaceStore.authError, '', 'Старый отказ не заменяет успешный вход');

for (const failure of [false, true]) {
    const pendingOldLogout = deferred<void>();
    const pendingExpiredHistory = deferred<Awaited<ReturnType<CandidateApi['listAnalyses']>>>();

    const logoutExpiryStore = new CandidateStore({
        ...api,
        login: async () => currentUserAfterLogin,
        listAnalyses: () => pendingExpiredHistory.promise,
        logout: () => pendingOldLogout.promise,
    });

    await logoutExpiryStore.checkSession();

    const expiringHistory = logoutExpiryStore.loadHistory();
    const obsoleteLogout = logoutExpiryStore.logout();

    pendingExpiredHistory.reject(new ApiError('session_expired', 'Session expired', 401));
    await expiringHistory;
    await logoutExpiryStore.login(currentUserAfterLogin.email, 'synthetic-password');

    if (failure) {
        pendingOldLogout.reject(new Error('Old logout failed'));
    } else {
        pendingOldLogout.resolve();
    }

    await obsoleteLogout;

    equal(logoutExpiryStore.user?.user_id, '2', 'Поздний выход не сбрасывает новый сеанс после 401');
    equal(logoutExpiryStore.authState, 'success', 'Поздний выход не меняет состояние нового входа');
    equal(logoutExpiryStore.authError, '', 'Поздний отказ выхода не появляется у нового пользователя');
}

let expiryClock = 0;

const timedMock = createMockApi(0, { sessionTtlMs: 1000, now: () => expiryClock });
const timedStore = new CandidateStore(timedMock);

await timedStore.checkSession();
await timedStore.login('learner-a@example.invalid', 'synthetic-password');

expiryClock = 1000;

await timedStore.loadHistory();

equal(timedStore.screen, 'login', 'Настоящее истечение mock API открывает вход');
assert(timedStore.authError.includes('истёк'), 'Причина истечения mock API сохраняется');

for (const sameAccount of [true, false]) {
    const resumeStore = new CandidateStore({
        ...api,
        me: async () => {
            throw new ApiError('session_expired', '', 401);
        },
        login: async ({ email }) => ({
            user_id: email === 'learner-a@example.invalid' ? '1' : '2',
            email,
        }),
    });

    await resumeStore.login('learner-a@example.invalid', 'synthetic-password');
    resumeStore.setScreen('create');
    resumeStore.setResumeFile(payload.resumeFile);
    resumeStore.setVacancyText(payload.vacancyText);
    await resumeStore.checkSession();

    equal(resumeStore.screen, 'login', 'При истечении сеанса открывается вход');
    equal(resumeStore.resumeFile, null, 'Файл не виден до успешного входа');

    const email = sameAccount ? 'learner-a@example.invalid' : 'learner-b@example.invalid';
    await resumeStore.login(email, 'synthetic-password');

    equal(resumeStore.screen, sameAccount ? 'create' : 'list', 'Возврат к форме доступен владельцу');
    equal(resumeStore.resumeFile, sameAccount ? payload.resumeFile : null, 'Файл остаётся только у владельца');
    equal(resumeStore.vacancyText, sameAccount ? payload.vacancyText : '', 'Текст остаётся только у владельца');
}

let revisionSubmissions = 0;
const revisionStore = new CandidateStore({
    ...api,
    createAnalysis: async (input) => {
        revisionSubmissions += 1;
        return api.createAnalysis(input);
    },
});
await revisionStore.login('learner-a@example.invalid', 'synthetic-password');
await revisionStore.selectAnalysis('9');

assert(revisionStore.canReviseAnalysis, 'Результат с текстом вакансии можно пересчитать с новым файлом');
revisionStore.beginResumeRevision();

equal(revisionStore.screen, 'create', 'Главное действие открывает форму');
equal(revisionStore.vacancyText, 'vacancy-9', 'Текст вакансии переносится в форму');
equal(revisionStore.resumeFile, null, 'Пользователь выбирает обновлённый файл сам');
equal(revisionSubmissions, 0, 'Переход не запускает анализ');

revisionStore.setScreen('list');
revisionStore.setScreen('create');
equal(revisionStore.vacancyText, '', 'Обычный новый анализ открывается с пустой формой');

const historyCalls: Array<string | undefined> = [];
let historyTailFails = true;
const pageStore = new CandidateStore({
    ...api,
    listAnalyses: async (cursor) => {
        historyCalls.push(cursor);

        if (cursor === undefined) {
            return { items: [await api.getAnalysis('3'), await api.getAnalysis('2')], next_cursor: 'tail' };
        }

        if (historyTailFails) {
            throw new Error('Second page unavailable');
        }

        return { items: [await api.getAnalysis('2'), await api.getAnalysis('1')], next_cursor: null };
    },
});
await pageStore.login('learner-a@example.invalid', 'synthetic-password');
assert(await pageStore.loadHistory(), 'Первая порция доступна');
equal(await pageStore.loadMoreHistory(), false, 'Сбой следующей порции виден');
equal(pageStore.historyState, 'success', 'Ошибка продолжения не скрывает историю');
equal(pageStore.items.map((item) => item.analysis_id).join(','), '3,2', 'Первая порция остаётся на экране');
equal(pageStore.historyMoreState, 'error', 'Есть отдельное состояние отказа для продолжения');

historyTailFails = false;
assert(await pageStore.loadMoreHistory(), 'Продолжение можно повторить');
equal(pageStore.items.map((item) => item.analysis_id).join(','), '3,2,1', 'Порядок сервера сохранён, повторов нет');
equal(pageStore.historyCursor, null, 'Следующего курсора нет');
equal(await pageStore.loadMoreHistory(), false, 'После конца истории запрос не отправляется');
equal(historyCalls.join(','), ',tail,tail', 'Повтор использует тот же курсор');

console.log('candidate_store_tests=PASS');
