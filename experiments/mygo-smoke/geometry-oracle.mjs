import { resolvePetNoticePlacement } from '../../src/main/noticePlacement.ts';

let input = '';
for await (const chunk of process.stdin) input += chunk;
const fixtures = JSON.parse(input);
process.stdout.write(
  JSON.stringify(
    fixtures.map(({ pet, area }) => {
      const { anchor: _anchor, ...bounds } = resolvePetNoticePlacement(pet, area, { width: 336, height: 188 });
      return bounds;
    })
  )
);
