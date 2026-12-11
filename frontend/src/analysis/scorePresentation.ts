export type ScoreBand = 'lessThanHalf' | 'half' | 'moreThanHalf' | 'all';

export type ScorePresentation =
    | { kind: 'measured'; score: number; band: ScoreBand }
    | { kind: 'unavailable' };

export function parseScore(value: unknown): number | null {
    if (typeof value !== 'number' || !Number.isInteger(value) || value < 0 || value > 100) {
        return null;
    }

    return value;
}

export function presentScore(value: unknown): ScorePresentation {
    const score = parseScore(value);

    if (score === null) {
        return { kind: 'unavailable' };
    }

    if (score < 50) {
        return { kind: 'measured', score, band: 'lessThanHalf' };
    }

    if (score === 50) {
        return { kind: 'measured', score, band: 'half' };
    }

    if (score === 100) {
        return { kind: 'measured', score, band: 'all' };
    }

    return { kind: 'measured', score, band: 'moreThanHalf' };
}
