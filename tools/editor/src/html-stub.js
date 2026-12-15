// Slim build: lang-markdown only imports lang-html for HTML inside markdown. Skill cards do not need
// html highlighting, so replace it (and its css/javascript dependencies) with a stub.
export const html = () => ({ support: [], language: { parser: undefined } });
export const htmlCompletionSource = () => null;
