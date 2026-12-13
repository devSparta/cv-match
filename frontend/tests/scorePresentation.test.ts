import { parseScore, presentScore } from '../src/analysis/scorePresentation';
import { deepEqual, equal } from './assert';

const expected = [
    [0, 'lessThanHalf'],
    [49, 'lessThanHalf'],
    [50, 'half'],
    [51, 'moreThanHalf'],
    [67, 'moreThanHalf'],
    [99, 'moreThanHalf'],
    [100, 'all'],
] as const;

for (const [score, band] of expected) {
    deepEqual(presentScore(score), { kind: 'measured', score, band },
        'Оценка попадает в свой диапазон');
}

for (const value of [undefined, null, '', '67', -1, 101, 67.5, Number.NaN]) {
    const score = parseScore(value);
    equal(score, null, 'Отсутствующее или недопустимое число не превращается в 0');
    equal(presentScore(score).kind, 'unavailable', 'Недопустимая оценка скрывается');
}

console.log('score_presentation_tests=PASS');
