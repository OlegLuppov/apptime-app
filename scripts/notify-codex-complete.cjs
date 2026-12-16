const { spawnSync } = require('node:child_process')

function notify(platform = process.platform, run = spawnSync) {
 let command
 let args

 if (platform === 'win32') {
  // String.raw сохраняет обратные слеши в AppID.
  const script = String.raw`
      $ErrorActionPreference = 'Stop'

      [Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
      [Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] > $null

      $xml = New-Object Windows.Data.Xml.Dom.XmlDocument
      $xml.LoadXml('<toast><visual><binding template="ToastGeneric"><text>Codex</text><text>Task completed</text></binding></visual></toast>')

      $toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
      $appId = '{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'

      [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appId).Show($toast)
    `

  command = 'powershell.exe'
  args = [
   '-NoProfile',
   '-NonInteractive',
   '-EncodedCommand',
   Buffer.from(script, 'utf16le').toString('base64'),
  ]
 } else if (platform === 'darwin') {
  command = 'osascript'
  args = ['-e', 'display notification "Task completed" with title "Codex"']
 } else {
  return
 }

 const result = run(command, args, {
  encoding: 'utf8',
  timeout: 10000,
  windowsHide: true,
 })

 if (result.error) {
  console.error('Не удалось запустить уведомление:', result.error.message)
 } else if (result.status !== 0) {
  console.error(
   `Не удалось отправить уведомление (код ${result.status}):`,
   result.stderr?.trim() || 'подробности отсутствуют'
  )
 }
}

if (require.main === module) notify()

module.exports = { notify }
