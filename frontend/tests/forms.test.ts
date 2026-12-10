import { ApiError, apiErrorField, apiErrorMessage } from '../src/api/apiError';
import {
    formatFileSize,
    hasFieldErrors,
    maxFileSize,
    validateCreateInput,
    validateEmail,
    validateLoginPassword,
    validatePassword,
    validatePasswordRepeat,
    validateResumeFile,
    validateVacancyText,
} from '../src/validation/forms';
import { assert, equal } from './assert';

const file = new File(['Synthetic resume'], 'resume.txt', { type: 'text/plain' });
const fallback = 'Не удалось выполнить действие. Попробуйте ещё раз.';

assert(validateEmail('   ') !== '', 'Пустой email отклоняется');
assert(validateEmail('learner.example.invalid') !== '', 'Email без @ отклоняется');
equal(validateEmail(' learner@example.invalid '), '', 'Пробелы по краям email допустимы');
assert(validateLoginPassword('') !== '', 'Пустой пароль входа отклоняется');
equal(validateLoginPassword(' short '), '', 'Вход не вводит новые правила сложности пароля');
equal(validatePassword('12345678'), '', 'Пароль из восьми символов подходит');
assert(validatePassword('1234567') !== '', 'Короткий пароль регистрации отклоняется');
equal(validatePassword('я'.repeat(36)), '', '72 байта UTF-8 допустимы');
assert(validatePassword('я'.repeat(37)) !== '', 'Превышение 72 байт отклоняется');
equal(validatePasswordRepeat('password ', 'password '), '', 'Пароль не обрезается');
assert(validatePasswordRepeat('password ', 'password') !== '', 'Пробелы в пароле значимы');

assert(validateResumeFile(null) !== '', 'Резюме должно быть выбрано');
assert(validateResumeFile(new File([], 'empty.txt')) !== '', 'Пустой файл отклоняется');
assert(validateResumeFile(new File(['resume'], 'resume.exe')) !== '', 'Неподдерживаемое расширение отклоняется');
equal(validateResumeFile(file), '', 'Текстовое резюме подходит');
equal(validateResumeFile(new File(['fixture'], 'RESUME.PDF')), '', 'Регистр расширения не влияет на подсказку формата');
equal(validateResumeFile(new File(['fixture'], 'resume.docx')), '', 'DOCX доступен для выбора');

const boundary = new File([new ArrayBuffer(maxFileSize)], 'boundary.txt');
const oversized = new File([new ArrayBuffer(maxFileSize + 1)], 'oversized.txt');

equal(validateResumeFile(boundary), '', 'Файл ровно на пределе допустим');
assert(validateResumeFile(oversized) !== '', 'Превышение на один байт отклоняется');
assert(validateVacancyText(' \n\t ') !== '', 'Одни пробелы не считаются вакансией');
equal(validateVacancyText('🙂'.repeat(20000)), '', 'Лимит считает Unicode-кодовые точки');
assert(validateVacancyText('🙂'.repeat(20001)) !== '', 'Превышение лимита вакансии отклоняется');
equal(hasFieldErrors(validateCreateInput({ resumeFile: file, vacancyText: 'Go' })), false, 'Корректный ввод не содержит ошибок');
equal(hasFieldErrors({ email: undefined }), false, 'Отсутствующее сообщение не блокирует форму');

equal(formatFileSize(50), '50 Б', 'Размер маленького файла показан в байтах');
equal(formatFileSize(1024), '1 КБ', 'Размер в КБ читаемый');
equal(formatFileSize(1024 * 1024), '1 МБ', 'Размер в МБ читаемый');

const tooLarge = new ApiError('payload_too_large', 'SQL: private data', 413, 'file');
const unsupported = new ApiError('unsupported_media_type', 'Internal parser details', 415, 'file');
const noText = new ApiError('unprocessable_entity', '/private/resume.pdf', 422, 'file');

assert(apiErrorMessage(tooLarge, fallback).includes('2 МБ'), '413 объясняет предел и действие');
assert(apiErrorMessage(unsupported, fallback).includes('TXT, PDF и DOCX'), '415 называет поддерживаемые форматы');
assert(apiErrorMessage(noText, fallback).includes('текст'), '422 объясняет проблему с текстом');
equal(apiErrorField(tooLarge), 'file', 'Ошибка размера относится к файлу');
equal(apiErrorField(new ApiError('invalid_credentials', 'Internal details', 401, 'password')), undefined, '401 остаётся общей ошибкой входа');
equal(apiErrorField(new ApiError('internal_error', 'Private path', 500, 'file')), undefined, 'Сбой сервера не обвиняет поле');
equal(apiErrorMessage(new Error('SQL password=secret'), fallback), fallback, 'Неизвестный Error не раскрывается пользователю');
equal(apiErrorMessage(new ApiError('internal_error', 'SQL password=secret', 500), fallback), fallback, '500 использует безопасный текст операции');
equal(apiErrorMessage(new ApiError('__proto__', 'Private details', 400), fallback), fallback, 'Неизвестный код обрабатывается безопасно');
assert(!apiErrorMessage(tooLarge, fallback).includes('SQL'), 'Даже известный код не раскрывает технический message');

console.log('form_tests=PASS');
