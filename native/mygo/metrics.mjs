import { calculateMainWindowMetrics } from '../../src/main/windowSizing.ts';

let input = '';
for await (const chunk of process.stdin) input += chunk;
const { size, workAreaSize } = JSON.parse(input);
console.log(JSON.stringify(calculateMainWindowMetrics(size, workAreaSize)));
