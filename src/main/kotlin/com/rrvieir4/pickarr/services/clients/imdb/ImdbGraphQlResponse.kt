package com.rrvieir4.pickarr.services.clients.imdb

data class ImdbGraphQlResponse(
    val data: ImdbGraphQlData?
)

data class ImdbGraphQlData(
    val chartTitles: ImdbChartTitles?
)

data class ImdbChartTitles(
    val edges: List<ImdbEdge>
)

data class ImdbEdge(
    val node: ImdbNode,
    val currentRank: Int
)

data class ImdbNode(
    val id: String,
    val originalTitleText: ImdbText,
    val releaseYear: ImdbYear?,
    val ratingsSummary: ImdbRatingsSummary
)

data class ImdbText(
    val text: String
)

data class ImdbYear(
    val year: Int
)

data class ImdbRatingsSummary(
    val aggregateRating: Double?,
    val voteCount: Int?
)
