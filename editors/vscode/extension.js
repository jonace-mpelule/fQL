const { LanguageClient } = require('vscode-languageclient/node');

let client;

exports.activate = () => {
  client = new LanguageClient(
    'fql',
    'FQL',
    { command: 'fql', args: ['lsp'] },
    { documentSelector: [{ scheme: 'file', language: 'fql' }] },
  );
  return client.start();
};

exports.deactivate = () => client?.stop();
