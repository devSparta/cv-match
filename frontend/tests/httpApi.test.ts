import { createHttpApi } from '../src/api/httpApi';
import { ApiError, apiErrorMessage } from '../src/api/apiError';
import { texts } from '../src/texts';
import type { CreatePhase } from '../src/types/candidate';
import { assert, equal } from './assert';

type TestFetch = (path: string, method: string, request: RequestInit) => Response | Promise<Response>;

const originalFetch = globalThis.fetch;
const file = new File(['Backend developer'], 'resume.txt', { type: 'text/plain' });
const input = { resumeFile: file, vacancyText: '  Go developer  ' };

function useServer(handler: TestFetch) {
    globalThis.fetch = async (target, request = {}) => {
        equal(request.credentials, 'include', 'Cookie отправляются вместе с запросом');

        const url = new URL(String(target), 'http://127.0.0.1:5173');

        return handler(url.pathname + url.search, request.method ?? 'GET', request);
    };
}

function json(body: unknown, status = 200) {
    return Response.json(body, { status });
}

function error(code: string, status: number, field?: string) {
    return json({ error: { code, field, message: 'Internal details' } }, status);
}

async function failure(work: () => Promise<unknown>): Promise<ApiError> {
    try {
        await work();
    } catch (reason) {
        if (reason instanceof ApiError) {
            return reason;
        }

        throw reason;
    }

    throw new Error('Ожидался отказ API');
}

const operationFallback = texts.error.create;
const errorMessages = [
    { code: 'analysis_unavailable', status: 422, expected: texts.error.api.analysis_unavailable },
    { code: 'unauthorized', status: 401, expected: texts.error.api.unauthorized },
    { code: 'invalid_vacancy', status: 422, expected: texts.error.field.vacancy_text },
    { code: 'unprocessable_entity', status: 422, field: 'vacancy_text', expected: texts.error.field.vacancy_text },
    { code: 'unprocessable_entity', status: 422, field: 'file', expected: texts.error.noText },
    { code: 'bad_request', status: 400, field: 'file', expected: texts.error.field.file },
    { code: 'bad_request', status: 400, field: 'unknown', expected: texts.error.checkInput },
    { code: 'unknown', status: 401, expected: texts.error.signInAgain },
    { code: 'unknown', status: 403, expected: texts.error.api.forbidden },
    { code: 'unknown', status: 413, expected: texts.error.tooMuchData },
    { code: 'unknown', status: 415, expected: texts.error.api.unsupported_media_type },
    { code: 'unknown', status: 422, expected: texts.error.checkInputAndFile },
    { code: 'unknown', status: 418, expected: operationFallback },
    { code: 'analysis_unavailable', status: 502, expected: operationFallback },
];

for (const { code, status, field, expected } of errorMessages) {
    const apiError = new ApiError(code, 'Internal details', status, field);
    equal(apiErrorMessage(apiError, operationFallback), expected, `Сообщение для ${status} ${code} ${field ?? ''}`);
}
equal(apiErrorMessage(new Error('Internal details'), operationFallback), operationFallback,
    'Для неизвестной ошибки выводится сообщение операции');

try {
    let active = false;
    let refreshes = 0;
    let checks = 0;

    useServer((path, method) => {
        if (path === '/api/v1/auth/refresh' && method === 'POST') {
            refreshes += 1;
            active = true;

            return new Response(null);
        }

        if (path === '/api/v1/me' && method === 'GET') {
            checks += 1;

            return active
                ? json({ user_id: '7', email: 'account@example.invalid' })
                : error('session_expired', 401);
        }

        throw new Error('Неожиданный запрос: ' + path);
    });

    const sessionApi = createHttpApi();
    const users = await Promise.all([sessionApi.me(), sessionApi.me()]);

    equal(refreshes, 1, 'Два запроса делят одно обновление cookie');
    equal(checks, 4, 'Каждый запрос повторяется один раз');
    equal(users[1].user_id, '7', 'Обновлённый сеанс подтверждён');
    equal(users[1].email, 'account@example.invalid', 'После обновления сеанса доступен email аккаунта');

    useServer((path, method) => {
        if (path === '/api/v1/auth/login' && method === 'POST') {
            return new Response(null);
        }

        if (path === '/api/v1/me' && method === 'GET') {
            return json({ user_id: '7', email: 'account@example.invalid' });
        }

        throw new Error('Неожиданный запрос: ' + path);
    });

    const signedIn = await createHttpApi().login({
        email: 'submitted@example.invalid',
        password: 'synthetic-password',
    });

    equal(signedIn.email, 'account@example.invalid', 'При входе отображается email из профиля');

    let uploads = 0;
    let statusCalls = 0;
    const phases: CreatePhase[] = [];

    const analysisRequestIds: Array<string | null> = [];
    useServer((path, method, request) => {
        analysisRequestIds.push(new Headers(request.headers).get('X-Request-ID'));

        if (method === 'POST' && path === '/api/v1/resumes') {
            uploads += 1;
            assert((request.body as FormData).get('file') instanceof File, 'Резюме передаётся в поле file');

            return json({ resume_id: '12', status: 'accepted' }, 201);
        }

        if (method === 'POST' && path === '/api/v1/resumes/12/parse') {
            return json({ resume_id: '12', status: 'parsed' });
        }

        if (method === 'POST' && path === '/api/v1/analyses') {
            const body = JSON.parse(String(request.body));
            equal(body.resume_id, '12', 'Анализ запускается для принятого резюме');
            equal(body.vacancy_text, 'Go developer', 'Текст передаётся без внешних пробелов');

            return json({ job_id: '42', status: 'queued' }, 202);
        }

        if (method === 'GET' && path === '/api/v1/analyses/42') {
            statusCalls += 1;

            if (statusCalls === 1) {
                return json({ job_id: '42', status: 'running' });
            }

            return json({
                job_id: '42',
                status: 'done',
                created_at: '2026-12-11T08:00:00Z',
                score_source: 'stub-v1',
                result: { score: 0 },
            });
        }

        throw new Error('Неожиданный запрос: ' + path);
    });

    const analysis = await createHttpApi().createAnalysis(input, {
        onPhase: (phase) => phases.push(phase),
    });

    equal(uploads, 1, 'Файл загружается один раз');
    assert(
        analysisRequestIds[0] !== null && /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(analysisRequestIds[0]),
        'Браузер создаёт UUID для запуска анализа',
    );
    equal(new Set(analysisRequestIds).size, 1, 'У загрузки, разбора, запуска и опроса один ID');
    equal(phases.join(','), 'uploading,parsing,starting,queued,analyzing', 'Пользователь видит отдельные этапы');
    equal(analysis.analysis_id, '42', 'Клиент использует ID задачи сервера');
    equal(analysis.result.score, 0, 'Оценка 0 остаётся корректным результатом');

    useServer((path) => path === '/api/v1/resumes'
        ? json({ resume_id: '12', status: 'accepted' }, 201)
        : error('unprocessable_entity', 422));
    const rejected = await failure(() => createHttpApi().createAnalysis(input));
    equal(rejected.field, 'file', 'Отказ разбора показан рядом с файлом');

    const originalRequestId = 'c0bb28eef0014908a12ab909133b1f91';
    const pollRequestId = '0b1c8281a9de42108f68b2a1ab6a9c49';
    useServer((path) => {
        switch (path) {
            case '/api/v1/resumes':
                return json({ resume_id: '13', status: 'accepted' }, 201);
            case '/api/v1/resumes/13/parse':
                return json({ resume_id: '13', status: 'parsed' });
            case '/api/v1/analyses':
                return json({ job_id: '44', status: 'failed' });
            case '/api/v1/analyses/44':
                return Response.json({
                    job_id: '44',
                    status: 'failed',
                    error: { code: 'analysis_unavailable', request_id: originalRequestId },
                }, { headers: { 'X-Request-ID': pollRequestId } });
            default:
                throw new Error('Неожиданный запрос: ' + path);
        }
    });
    const failedAnalysis = await failure(() => createHttpApi().createAnalysis(input));
    equal(failedAnalysis.requestId, originalRequestId, 'Ошибка задачи сохраняет ID её исходного запуска');

    useServer((path) => {
        const historyItem = {
            analysis_id: '43',
            vacancy_text: 'Go developer',
            created_at: '2026-12-11T08:00:00Z',
            score_source: 'requirements-v1',
        };

        if (path === '/api/v1/analyses?cursor=after%2F10%2B') {
            return json({ items: [historyItem], next_cursor: null });
        }

        if (path === '/api/v1/analyses/43') {
            return json({ ...historyItem, job_id: '43', status: 'done', result: {} });
        }

        throw new Error('Неожиданный запрос: ' + path);
    });

    const partialApi = createHttpApi();
    const partial = await partialApi.getAnalysis('43');
    const history = await partialApi.listAnalyses('after/10+');

    equal(history.items[0].result.score, null, 'История сохраняет запись без оценки');
    equal(partial.result.score, null, 'Отсутствующее число не заменяется нулём');
    equal(partial.vacancy_text, 'Go developer', 'Текст доступен даже без оценки');

    const vacanciesApi = createHttpApi().listVacancies!;
    const vacanciesSignal = new AbortController().signal;
    useServer((path) => {
        equal(path, '/api/v1/analyses/42/vacancies', 'Подборка запрашивается отдельно от анализа');
        return new Response(null, { status: 204 });
    });
    equal(await vacanciesApi('42', null, vacanciesSignal), null, 'Без источника раздел скрыт');

    useServer((path) => {
        equal(path, '/api/v1/analyses/42/vacancies?cursor=rank%2Bid', 'Курсор вакансий передаётся без потерь');
        return json({ items: [], next_cursor: null });
    });
    const emptyVacancies = await vacanciesApi('42', 'rank+id', vacanciesSignal);
    equal(emptyVacancies?.items.length, 0, 'Пустая подборка отличается от отключённого источника');

    useServer(() => json({
        items: [{ id: 'one', title: 'Go Developer', url: 'https://example.invalid/jobs/one', score: 0 }],
        next_cursor: null,
    }));
    equal((await vacanciesApi('42', null, vacanciesSignal))?.items[0].score, 0, 'Нулевая оценка вакансии сохраняется');

    useServer(() => json({
        items: [{ id: 'one', title: 'Go Developer', url: 'https://example.invalid/jobs/one', score: 101 }],
        next_cursor: null,
    }));
    equal((await failure(() => vacanciesApi('42', null, vacanciesSignal))).code, 'invalid_response',
        'Вакансия с некорректной оценкой не отображается');

    useServer(() => { throw new TypeError('Fetch failed'); });
    const network = await failure(() => createHttpApi().me());
    useServer(() => error('internal_error', 500));
    const server = await failure(() => createHttpApi().me());

    equal(network.code, 'network_error', 'Ошибка соединения имеет отдельное сообщение');
    equal(server.status, 500, 'Отказ сервера сохраняет HTTP-статус');
    assert(apiErrorMessage(network, 'Сбой сервера') !== apiErrorMessage(server, 'Сбой сервера'),
        'В сообщениях различаются сбой сети и сбой сервера');
} finally {
    globalThis.fetch = originalFetch;
}

console.log('http_api_tests=PASS');
