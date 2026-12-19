package ai.router.sdk.examples

import ai.router.sdk.AiRouterClient
import ai.router.sdk.chat.ChatMessage
import ai.router.sdk.chat.ChatRole
import ai.router.sdk.chat.ChatSettings
import ai.router.sdk.chat.ContentPart
import ai.router.sdk.chat.JsonSchema
import ai.router.sdk.chat.ResponseFormat
import ai.router.sdk.schema.NoAdditionalProperties
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.jupiter.api.DisplayName
import org.junit.jupiter.api.Test
import kotlin.test.assertTrue

class StructuredOutputExample {

    @Serializable
    @NoAdditionalProperties
    data class WeatherInfo(
        val city: String,
        val tempCelsius: Double,
        val condition: String,
    )

    @Test
    @DisplayName("Structured output with a serializer or a caller-supplied JSON Schema")
    fun run() = runBlocking {
        AiRouterClient(SERVER_URL).use { client ->
            val weatherFormat = ResponseFormat(WeatherInfo.serializer())
            val instruction = "Extract weather information from the text."
            val messages = listOf(
                ChatMessage(ChatRole.SYSTEM, listOf(ContentPart.Text(instruction))),
                ChatMessage(ChatRole.USER, listOf(ContentPart.Text("It's 22°C and sunny in Berlin today."))),
            )
            val settings = ChatSettings(CHAT_MODEL, CHAT_EFFORT, responseFormat = weatherFormat)
            val weather: WeatherInfo = weatherFormat.decode(client.chat.send(settings, messages))
            assertTrue(weather.city.isNotBlank(), "expected non-empty city (got $weather)")

            val schema = Json.parseToJsonElement(
                """
                {
                    "type": "object",
                    "properties": {"city": {"type": "string"}},
                    "required": ["city"],
                    "additionalProperties": false
                }
                """.trimIndent(),
            ).jsonObject
            val city = client.chat.send(settings.copy(responseFormat = JsonSchema("city", schema)), messages)
            assertTrue(Json.parseToJsonElement(city.message.text) is JsonObject)
        }
    }
}
