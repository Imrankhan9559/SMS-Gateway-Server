# SMS Gateway — Setup & Integration Guide

This server turns an Android phone into an SMS gateway. The phone sends and receives SMS, while this website and API let you manage messages from anywhere.

- Website login: {{BASE_URL}}/login
- Dashboard: {{BASE_URL}}/dashboard
- API base URL: {{API_BASE}}
- Keepalive URL: {{API_BASE}}/webhooks/v1/keepalive

## 1. What you need

- An Android phone with an active SIM card and SMS service.
- The SMS Gateway Android app installed on that phone.
- Your website **Login ID** and **API password** from the dashboard.
- This server URL: `{{API_BASE}}/mobile/v1`

The website login uses a short-lived **Login Code** generated inside the Android app. The API password shown on the dashboard is a separate, recoverable credential for scripts and other apps.

## 2. Set up the Android app

1. Open the SMS Gateway app on the Android phone.
2. Set the **server URL** to `{{API_BASE}}/mobile/v1`.
3. If the server is in private mode, enter the server private token supplied by the administrator.
4. Sign in or create an account. Use the same account you use for this website.
5. Allow the permissions the app requests: SMS, phone state/SIM information, notifications, and background activity.
6. Turn the gateway/service **on**.
7. In Android settings, open **Apps → SMS Gateway → Battery** and choose **Unrestricted** (or disable battery optimization for the app). This is important on Xiaomi, Samsung, Huawei, Oppo, Vivo, and other phones that aggressively stop background apps.
8. Enable **Auto start** in the app if it is available. New builds enable it by default and register the app to restart after a phone reboot.
9. Keep the phone connected to Wi-Fi or mobile data and, ideally, connected to a charger.

### Generate a website Login Code

1. In the Android app, open the account/sign-in area.
2. Tap **Login Code** (one-time code).
3. Copy the code. It expires after about 5 minutes and can only be used once.

## 3. Sign in to the website

1. Open {{BASE_URL}}/login.
2. Enter the phone number shown in the Android app, or your **Login ID** (for example `ABC123`).
3. Enter the one-time Login Code.
4. Tap **Open dashboard**.

The app shares only the last four digits of your SIM number. If the number is unavailable, sign in with your Login ID and a fresh code.

## 4. Use the dashboard

- **Service credentials** — copy your Login ID, API password, API base URL, and automatic incoming-SMS webhook URL.
- **Android devices** — see which phones are connected, their last contact time, and SIM details.
- **Send an SMS** — enter recipients, type a message, choose a device or SIM if needed, and queue the SMS.
- **History → Sent** — see queued, sent, delivered, failed, and cancelled messages. By default, the server keeps unencrypted sent messages and recipient numbers readable until cleanup. Previously hashed text cannot be recovered.
- **History → Received** — incoming SMS are stored automatically after the dashboard configures the private incoming webhook.
- **Uptime & keepalive** — copy the keepalive URL and set up a free external monitor.

## 5. Send SMS from another app or script

Authenticate with HTTP Basic auth using your **Login ID** as the username and your **API password** as the password.

### cURL

```bash
curl -X POST "{{API_BASE}}/3rdparty/v1/messages" \
  -u "YOUR_LOGIN_ID:YOUR_API_PASSWORD" \
  -H "Content-Type: application/json" \
  -d '{
    "phoneNumbers": ["79990001234"],
    "textMessage": {"text": "Hello from SMS Gateway"},
    "withDeliveryReport": true
  }'
```

A successful request returns HTTP `202 Accepted` and a message state. The phone sends the SMS as soon as it polls or receives the server event.

### Python

```python
import requests

response = requests.post(
    "{{API_BASE}}/3rdparty/v1/messages",
    auth=("YOUR_LOGIN_ID", "YOUR_API_PASSWORD"),
    json={
        "phoneNumbers": ["79990001234"],
        "textMessage": {"text": "Hello from Python"},
        "withDeliveryReport": True,
    },
    timeout=30,
)

response.raise_for_status()
print(response.json())
```

### Node.js

```js
const credentials = Buffer.from(
  `${process.env.SMS_LOGIN_ID}:${process.env.SMS_API_PASSWORD}`
).toString("base64");

const response = await fetch("{{API_BASE}}/3rdparty/v1/messages", {
  method: "POST",
  headers: {
    Authorization: `Basic ${credentials}`,
    "Content-Type": "application/json",
  },
  body: JSON.stringify({
    phoneNumbers: ["79990001234"],
    textMessage: { text: "Hello from Node.js" },
    withDeliveryReport: true,
  }),
});

if (!response.ok) {
  throw new Error(`SMS Gateway returned ${response.status}: ${await response.text()}`);
}

console.log(await response.json());
```

### Optional message fields

- `deviceId` — choose a specific Android device.
- `simNumber` — `1`, `2`, or `3` to choose a SIM card.
- `withDeliveryReport` — request a carrier delivery report.
- `id` — supply your own message ID (otherwise the server generates one).

## 6. Receive incoming SMS in your own service

The dashboard automatically creates a private server webhook so incoming SMS appear in **History → Received**. This internal webhook should not be edited unless you know what you are doing.

To forward incoming SMS to your own application, create a webhook with the third-party API:

```bash
curl -X POST "{{API_BASE}}/3rdparty/v1/webhooks" \
  -u "YOUR_LOGIN_ID:YOUR_API_PASSWORD" \
  -H "Content-Type: application/json" \
  -d '{
    "url": "https://example.com/my-sms-webhook",
    "event": "sms:received"
  }'
```

The Android phone posts an event containing the sender, recipient, SIM number, message text, and received timestamp. Return HTTP `2xx` quickly; process long-running work asynchronously.

Useful events include `sms:received`, `sms:sent`, `sms:delivered`, and `sms:failed`.

## 7. Keep the service online

### Server keepalive

Free hosting plans may pause an idle service. Create a free HTTP monitor at UptimeRobot (or another uptime service):

1. Add a new **HTTP(S)** monitor.
2. URL: `{{API_BASE}}/webhooks/v1/keepalive`
3. Interval: 5 minutes.
4. Enable alerts so you know if the server stops responding.

The keepalive endpoint checks the server and database and returns `{"status":"ok"}` when healthy.

### Android reliability

- Enable **Auto start** and let the app restart after reboot.
- Set the app battery mode to **Unrestricted**.
- Allow notifications; the app uses a foreground service while connected.
- Keep mobile data or Wi-Fi enabled.
- If the phone is force-stopped by the user or by a very aggressive battery manager, open the app once to restart it. Android does not allow apps to restart themselves after a force-stop.
- The app automatically reconnects its event stream and retries pending work. Keeping the phone charged prevents the OS from suspending the app.

## 8. Troubleshooting

| Problem | What to do |
| --- | --- |
| Login code rejected | Generate a new Login Code in the Android app. Codes expire after about 5 minutes and work once. |
| Phone number does not match | Use your Login ID instead. Phone numbers may be hidden by Android. |
| No Android device shown | Open the app, check the server URL, sign in, turn the gateway on, and refresh the dashboard. |
| SMS stays Pending | Make sure the phone is online, has signal, and the app has SMS permission. Check the device status and battery settings. |
| Queue is full | Wait for the phone to send pending messages, then retry. |
| Received history is empty | Open the dashboard once to configure the internal webhook, then send an SMS to the phone and refresh. |
| Server is slow to wake | The hosting plan paused the service. Set up the UptimeRobot keepalive monitor. |

## 9. Security

- Treat the **API password** like a password. It can send SMS and access your account's API.
- The incoming webhook URL contains a secret token. Do not publish it.
- Use HTTPS only. The website session cookie is HttpOnly and SameSite-protected.
- Log out on shared computers.
- If a credential is exposed, change access through the server administrator immediately.

For server administration, keep database credentials and the gateway private token in environment variables rather than committing them to source control.
