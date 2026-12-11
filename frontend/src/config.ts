const apiBaseUrl = import.meta.env?.VITE_API_BASE_URL?.trim() || '/api/v1';

export const API_BASE_URL = apiBaseUrl.replace(/\/+$/, '');
