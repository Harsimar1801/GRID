const fs = require('node:fs');
const numbers = [1, 2, 3, 4].map(n => n * n);
fs.writeFileSync('/output/grid.js', 'export default ' + JSON.stringify(numbers) + ';\n');
console.log('Built grid.js');
