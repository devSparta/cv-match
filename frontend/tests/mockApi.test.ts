import { ApiError } from '../src/api/apiError';
import { createMockApi } from '../src/api/mockApi';
import { assert, deepEqual, equal, rejects } from './assert';

// Создаём подмену и проверяем её собственными понятными функциями.
const api = createMockApi();
const file = new File(['synthetic resume'], 'candidate.txt', { type: 'text/plain' });

await rejects(() => api.me(), 'вход без пользователя должен отклоняться');
await api.login({ email: 'learner-a@example.invalid', password: 'synthetic-password' });
equal((await api.me()).email, 'learner-a@example.invalid', 'email пользователя сохраняется');
deepEqual((await api.listAnalyses()).items, [], 'новая история пуста');

// Ноль - корректная оценка и не должен заменяться значением по умолчанию.
const first = await api.createAnalysis({
  resumeFile: file,
  vacancyText: '  Go backend и PostgreSQL\n',
});
equal(first.vacancy_text, '  Go backend и PostgreSQL\n', 'исходные пробелы и перенос сохраняются');
const second = await api.createAnalysis({
  resumeFile: file,
  vacancyText: 'React frontend и Docker',
});
equal(first.result.score, 0, 'backend-запись получает ноль');
equal(second.result.score, 100, 'frontend-запись получает сто');
equal((await api.getAnalysis(first.analysis_id)).result.score, 0, 'get ищет по ID');
deepEqual(
  (await api.listAnalyses()).items.map((item: { analysis_id: string }) => item.analysis_id),
  ['2', '1'],
  'история возвращается от новой записи к старой',
);

// Следующий отказ потребляется один раз.
api.failNext('createAnalysis');
await rejects(
  () => api.createAnalysis({ resumeFile: file, vacancyText: 'synthetic retry' }),
  'управляемый отказ должен отклонить Promise',
);
equal((await api.listAnalyses()).items.length, 2, 'отказ не создаёт запись');

const isolatedApi = createMockApi(0);
const secondCredentials = {
    email: 'learner-b@example.invalid',
    password: 'another-synthetic-password',
};

await isolatedApi.register(secondCredentials);
await rejects(() => isolatedApi.me(), 'регистрация не выполняет вход автоматически');
await rejects(() => isolatedApi.register(secondCredentials), 'повторный email отклоняется');

await rejects(
    () => isolatedApi.register({ email: 'short@example.invalid', password: 'short' }),
    'короткий пароль отклоняется',
);

await rejects(
    () => isolatedApi.register({ email: 'long@example.invalid', password: 'я'.repeat(37) }),
    'длина пароля проверяется в байтах UTF-8',
);

await isolatedApi.login({ email: 'learner-a@example.invalid', password: 'synthetic-password' });
const privateAnalysis = await isolatedApi.createAnalysis({ resumeFile: file, vacancyText: 'synthetic' });
await isolatedApi.logout();
await isolatedApi.login(secondCredentials);

deepEqual((await isolatedApi.listAnalyses()).items, [], 'история другого пользователя не выдаётся');
await rejects(() => isolatedApi.getAnalysis(privateAnalysis.analysis_id), 'чужой анализ недоступен');

await isolatedApi.logout();
isolatedApi.failNext('login');

await rejects(
    () => isolatedApi.login({ email: 'learner-a@example.invalid', password: 'synthetic-password' }),
    'можно вызвать отказ входа',
);

await isolatedApi.login({ email: 'learner-a@example.invalid', password: 'synthetic-password' });
const copy = await isolatedApi.getAnalysis(privateAnalysis.analysis_id);
copy.result.score = 75;

equal(
    (await isolatedApi.getAnalysis(privateAnalysis.analysis_id)).result.score,
    0,
    'изменение ответа не меняет сохранённый результат',
);

const controlledError = new ApiError('payload_too_large', 'Synthetic oversized file', 413, 'file');

isolatedApi.failNext('createAnalysis', controlledError);

try {
    await isolatedApi.createAnalysis({ resumeFile: file, vacancyText: 'Controlled rejection' });

    throw new Error('Expected controlled rejection');
} catch (error) {
    assert(error === controlledError, 'failNext сохраняет выбранную причину отказа');
}

await isolatedApi.createAnalysis({ resumeFile: file, vacancyText: 'Retry after controlled rejection' });

const credentialsErrors: ApiError[] = [];

for (const credentials of [
    { email: 'missing@example.invalid', password: 'synthetic-password' },
    { email: 'learner-a@example.invalid', password: 'wrong-password' },
]) {
    try {
        await isolatedApi.login(credentials);

        throw new Error('Expected credentials rejection');
    } catch (error) {
        assert(error instanceof ApiError, 'Ошибка входа содержит код и статус');
        credentialsErrors.push(error as ApiError);
    }
}

equal(credentialsErrors[0].code, 'invalid_credentials', 'Неверный вход имеет общий код');
equal(credentialsErrors[0].status, 401, 'Неверный вход имеет статус 401');
equal(credentialsErrors[0].code, credentialsErrors[1].code, 'Нет пользователя и неверный пароль имеют одинаковый код');
equal(credentialsErrors[0].message, credentialsErrors[1].message, 'Нет пользователя и неверный пароль имеют одинаковый message');
equal(credentialsErrors[0].field, undefined, 'Неверный вход не раскрывает виноватое поле');

console.log('mock_api_tests=PASS');
